// Run from the repository root after building both sites. Only the disposable
// build directories get capture pages. Never publish them with the website.
import { capture } from "./visual-capture.mjs";
import { detailCrop, markChanges, measureChange } from "./visual-markup.mjs";
import { spawnSync } from "node:child_process";
import { appendFileSync, mkdirSync, readFileSync, renameSync, writeFileSync } from "node:fs";
import { createRequire } from "node:module";

const { PNG } = createRequire(new URL("../site/package.json", import.meta.url))("pngjs");
const [base, baseDir, headDir] = process.argv.slice(2);
const pages = { home: "/", docs: "/docs/", agents: "/docs/agents/" };
const out = "visual-review";
mkdirSync(out, { recursive: true });

function prepare(dir, width, height) {
  for (const [name, url] of Object.entries(pages)) {
    // Force an exact layout viewport even when Chrome's minimum window width
    // exceeds the requested phone width.
    const html = `<!doctype html>
<style>body {margin:0} iframe {border:0;display:block}</style>
<script>localStorage.setItem("motion","off");sessionStorage.setItem("motion","off")</script>
<iframe width="${width}" height="${height}" src="${url}"></iframe>
<script>
  const frame = document.querySelector("iframe");
  window.addEventListener("load", () => {
    const doc = frame.contentDocument;
    const style = doc.createElement("style");
    style.textContent = "* {scroll-behavior:auto!important;animation:none!important;transition:none!important}";
    doc.head.append(style);
  });
</script>`;
    writeFileSync(`${dir}/screenshot-${name}.html`, html);
  }
}

function compare(label, build, width, height, expected, flags) {
  const summary = process.env.GITHUB_STEP_SUMMARY;
  if (summary) appendFileSync(summary, `## ${label} at ${width}×${height}\n`);
  const report = capture(label, expected, overrides => {
    if (overrides.GOMAXPROCS) {
      renameSync(`${out}/${label}.json`, `${out}/${label}.first-attempt.json`);
      if (summary) appendFileSync(summary, "\n### Retry after Chrome timed out · serial capture\n\n");
    }
    const run = spawnSync("./ci-kit", [
      "visual-diff", "--json", ...(summary ? ["--summary"] : []), ...flags,
      "--base", base, "--base-dir", `${baseDir}/${build}`, "--head-dir", `${headDir}/${build}`,
      "--viewport-width", String(width), "--viewport-height", String(height),
      "--wait-ms", "1800", "--output-dir", `${out}/${label}`, "--fail-on-diff=false",
    ], { env: { ...process.env, ...overrides }, encoding: "utf8", stdio: ["ignore", "pipe", "inherit"] });
    if (run.stdout) writeFileSync(`${out}/${label}.json`, run.stdout);
    return run;
  });
  for (const result of report.results) {
    const files = result.status === "new" ? [result.head_png] : [result.base_png, result.head_png];
    const images = files.map(file => {
      const image = PNG.sync.read(readFileSync(file));
      if (image.width !== width || image.height !== height) throw Error(`Wrong dimensions in ${file}`);
      if (!image.data.some((channel, i) => channel !== image.data[i % 4])) throw Error(`Blank capture in ${file}`);
      return image;
    });
    if (result.diff_pixels > 0) {
      result.appearance = measureChange(images[0], images[1], result.regions[0]);
      images.forEach((image, i) => {
        const file = files[i];
        markChanges(image, result.regions);
        writeFileSync(file.replace(/\.png$/, ".marked.png"), PNG.sync.write(image));
        const detail = detailCrop(image, result.regions[0]);
        writeFileSync(file.replace(/\.png$/, ".detail.png"), PNG.sync.write(detail));
      });
    }
    console.log(label, result.id, result.status, result.diff_pixels, "changed pixels");
  }
  writeFileSync(`${out}/${label}.json`, JSON.stringify(report));
}

const { entries } = JSON.parse(readFileSync(`${headDir}/storybook-static/index.json`, "utf8"));
const count = Object.values(entries).filter(entry => entry.type === "story").length;
compare("Storybook", "storybook-static", 1440, 900, count, ["--all"]);

// Use a separate URL mapping for page captures so normal visual-diff runs
// against Storybook never try to open the temporary site wrappers.
const config = `${out}/pages.yml`;
const paths = Object.keys(pages).map(name => `/screenshot-${name}.html`);
writeFileSync(config, JSON.stringify({ version: 1, visual_diff: { stories: [{ files: ["**"], paths }] } }));
for (const [width, height] of [[1440, 900], [390, 844]]) {
  for (const dir of [baseDir, headDir]) prepare(`${dir}/dist`, width, height);
  compare(`Site-${width}`, "dist", width, height, paths.length, ["--config", config]);
}
