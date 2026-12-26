// Optional maintenance task. Run in site/ with ci-kit and Chrome available.
// Present a tiny Storybook-compatible catalog to the actual visual-diff command.
import { execFileSync } from "node:child_process";
import { copyFileSync, mkdirSync, mkdtempSync, writeFileSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";

const ids = ["button--primary", "button--loading", "card--default", "cart--empty"];
const entries = Object.fromEntries(ids.map(id => [id, { id, type: "story" }]));
const root = mkdtempSync(join(tmpdir(), "ci-kit-demo-"));
try {
  for (const version of ["base", "head"]) {
    const dir = join(root, version);
    mkdirSync(dir);
    writeFileSync(join(dir, "index.json"), JSON.stringify({ entries }));
    copyFileSync("scripts/checkout.html", join(dir, "iframe.html"));
    copyFileSync("node_modules/@fontsource-variable/geist/files/geist-latin-wght-normal.woff2", join(dir, "font.woff2"));
    writeFileSync(join(dir, "version.js"), `const updated = ${version === "head"}`);
  }
  const bin = process.env.CI_KIT_BIN || "ci-kit";
  execFileSync(bin, ["schema", "visual-diff"]);
  const report = JSON.parse(execFileSync(bin, [
    "visual-diff", "--json", "--all", "--base", "HEAD", "--fail-on-diff=false",
    "--base-dir", join(root, "base"), "--head-dir", join(root, "head"),
    "--viewport-width", "960", "--viewport-height", "440", "--output-dir", join(root, "out"),
  ]));
  if (report.results.length !== ids.length || report.results.some(r => r.status === "error")) {
    throw Error(JSON.stringify(report));
  }
  mkdirSync("public/checkout", {recursive: true});
  const results = {};
  for (const r of report.results) {
    const id = r.id;
    results[id] = { changed: r.diff_pixels, total: r.total_pixels };
    for (const version of ["base", "head", "diff"]) {
      if (version === "head" && r.diff_pixels === 0) continue;
      copyFileSync(r[version + "_png"], `public/checkout/${id}.${version}.png`);
    }
  }
  writeFileSync("src/checkout.json", JSON.stringify(results, null, 2) + "\n");
} finally {
  rmSync(root, { force: true, recursive: true });
}
