// Runs separately from the site builds. Treat every artifact field as data.
import { execFileSync } from "node:child_process";
import { readFileSync, lstatSync } from "node:fs";
import { createHash } from "node:crypto";
import { pathToFileURL } from "node:url";

const marker = "<!-- ci-kit:visual-review -->";
const branch = "ci-kit-visuals";
const labels = ["Storybook", "Site-1440", "Site-390"];

export function collect(head) {
  const rows = [];
  const images = new Map();
  for (const label of labels) {
    const report = JSON.parse(readFileSync(`visual-review/${label}.json`, "utf8"));
    if (report.head !== head || report.errors || report.omitted_targets || !report.results?.length) {
      throw Error("Missing or stale visual results");
    }
    for (const result of report.results) {
      const { id, status, diff_pixels: pixels } = result;
      if (typeof id !== "string" || (status === "new" && pixels !== 0) || !["pass", "new", "fail"].includes(status) || !Number.isSafeInteger(pixels) || pixels < 0 ||
          !/^(?:url:\/screenshot-)?[a-z0-9.-]{1,120}$/.test(id)) throw Error("Invalid visual result");
      const name = id.replace(/^url:\/screenshot-/, "").replace(/\.html$/, "");
      const row = { label, name, status, pixels, files: [] };
      rows.push(row);
      if (status === "pass" && !pixels) continue;
      if (pixels) row.description = describeChange(result);
      const kinds = status === "new" ? ["head"] : ["base", "head"];
      for (const kind of kinds) {
        const original = result[`${kind}_png`];
        const expected = `visual-review/${label}/${id.replace(":/", "__")}.${kind}.png`;
        if (original !== expected) throw Error("Unexpected screenshot path");
        for (const suffix of pixels ? [".marked", ".detail"] : [""]) {
          const png = expected.replace(/\.png$/, suffix + ".png");
          const stat = lstatSync(png);
          if (!stat.isFile() || stat.size > 5000000) throw Error("Unexpected screenshot path or size");
          const data = readFileSync(png);
          if (data.subarray(0, 8).toString("hex") !== "89504e470d0a1a0a") throw Error("Invalid PNG");
          const file = `${label}-${name}.${kind}${suffix}.png`;
          images.set(file, data);
          if (suffix === ".detail") (row.details ??= []).push(file);
          else row.files.push(file);
        }
      }
    }
  }
  return { rows, images };
}

// Translate only measured numbers and allow-listed positions into prose.
// Never insert a supplied caption into Markdown or HTML.
export function describeChange(result) {
  const region = result.regions?.[0];
  if (!region) return "";
  const { width, height, position, shift } = region;
  const bounded = n => Number.isSafeInteger(n) && Math.abs(n) <= 10000;
  if (!bounded(width) || !bounded(height) || width < 1 || height < 1) return "";
  const place = typeof position === "string" && /^(center|(top|middle|bottom) (left|center|right))$/.test(position)
    ? " (" + position + ")" : "";
  const target = `The ${width}×${height} area${place}`;
  if (shift && bounded(shift.dx) && bounded(shift.dy) && (shift.dx || shift.dy)) {
    const dx = shift.dx && `${Math.abs(shift.dx)} px ${shift.dx < 0 ? "left" : "right"}`;
    const dy = shift.dy && `${Math.abs(shift.dy)} px ${shift.dy < 0 ? "up" : "down"}`;
    return `${target} contains a shift of ${[dx, dy].filter(Boolean).join(" and ")}.`;
  }
  const { from, to, whiteDetails, insetCorners } = result.appearance ?? {};
  if (![from, to].every(n => Number.isInteger(n) && n >= 0 && n <= 0xffffff) || from === to) {
    return `${target} is the largest changed region.`;
  }
  const color = rgb => {
    if (rgb === 0xffffff) return "white";
    if (rgb === 0) return "black";
    const r = rgb >> 16, g = rgb >> 8 & 255, b = rgb & 255;
    const max = Math.max(r, g, b), min = Math.min(r, g, b);
    const tint = min > 180 ? "pale " : max < 200 && min < 90 ? "dark " : "";
    if (max - min < 15) return tint + "gray";
    // Broad hue names only. Show the hex values for closely related colors.
    const span = max - min;
    let sector;
    if (max === r) sector = (g - b) / span;
    else if (max === g) sector = 2 + (b - r) / span;
    else sector = 4 + (r - g) / span;
    const hue = Math.round((sector + 6) * 2) % 12;
    return tint + ["red", "orange", "yellow", "lime", "green", "green", "cyan", "blue", "blue", "purple", "magenta", "pink"][hue];
  };
  const details = [whiteDetails === true && "white details", insetCorners === true && "more rounded corners"].filter(Boolean);
  const sameName = color(from) === color(to);
  const name = rgb => sameName ? "#" + rgb.toString(16).padStart(6, "0") : color(rgb);
  return `${target} changed from ${name(from)} to ${name(to)}${details.length ? ", with " + details.join(" and ") : ""}.`;
}

function title(row) {
  const names = new Map([
    ["lint", "Lint error state"], ["ci-doctor", "CI Doctor"], ["pr-brief", "PR Brief"], ["setup-form", "Setup"], ["visual-diff", "Visual Diff"],
  ]);
  const key = row.name.replace(/^tools--/, "");
  const name = names.get(key) ?? key.replaceAll("-", " ").replace(/\b[a-z]/g, c => c.toUpperCase());
  return row.label === "Storybook" ? name : name + (row.label === "Site-390" ? " · Mobile" : " · Desktop");
}

export function comment({ head, run, rows, root, previous = "", digest }) {
  const changed = rows.filter(row => row.pixels > 0);
  const fresh = rows.filter(row => row.status === "new");
  const same = rows.length - changed.length - fresh.length;
  const revision = `[${head.slice(0, 7)}](${run})`;
  if (same === rows.length) {
    return `${marker}\n✅ **No visual changes** · ${same} capture${same === 1 ? "" : "s"} · ${revision}`;
  }

  const lines = [marker, "### Visual review", "",
    `${changed.length} changed · ${fresh.length} new · ${same} unchanged`];
  const picture = (file, alt, link = file) => `[![${alt}](${root}/${file})](${root}/${link})`;
  function pair(row, files) {
    const name = title(row);
    lines.push("", "| Before | After |", "| --- | --- |",
      `| ${picture(files[0], name + " before", row.files[0])} | ${picture(files[1], name + " after", row.files[1])} |`);
  }

  if (changed.length) {
    for (const row of changed) {
      lines.push("", `**${row.label === "Storybook" ? "Storybook · " : ""}${title(row)}** · ${row.pixels.toLocaleString("en-US")} changed pixel${row.pixels === 1 ? "" : "s"}`);
      if (row.description) lines.push("", row.description);
      pair(row, row.details);
      lines.push("", "<details><summary>Full screenshots with changes outlined</summary>");
      pair(row, row.files);
      lines.push("", "</details>");
    }
  }
  if (fresh.length) {
    const gallery = fresh.length === 1
      ? `Review new ${fresh[0].label === "Storybook" ? "Storybook " : ""}view · “${title(fresh[0])}”`
      : `Review ${fresh.length} new views`;
    lines.push("", `<details><summary>${gallery}</summary>`, "",
      "These views have no previous screenshot to compare.");
    for (const row of fresh) {
      lines.push("", `#### ${title(row)}`, "", picture(row.files[0], title(row)));
    }
    lines.push("", "</details>");
  }

  const stamp = `<!-- reviewed:${head}:${digest} -->`;
  const prompt = fresh.length === 1 ? `Expand **${title(fresh[0])}**. Pick one`
    : fresh.length ? "Review all new views, then check one box" : "Check one box";
  lines.push("", `${prompt} for ${revision}.`, "", stamp, "");
  const choices = ["Approve visuals", "Request visual changes"];
  const priorLines = new Set(previous.split(/\r?\n/));
  const selected = choices.filter(choice => priorLines.has(`- [x] ${choice}`) || priorLines.has(`- [X] ${choice}`));
  for (const choice of choices) {
    const checked = priorLines.has(stamp) && selected.length === 1 && selected[0] === choice;
    lines.push(`- [${checked ? "x" : " "}] ${choice}`);
  }
  return lines.join("\n");
}

// Only names validated by collect() and base64-encoded PNGs enter this document.
// Radio buttons keep the comparison usable without scripts or remote requests.
export function gallery({ rows, images, head }) {
  const changed = rows.filter(r => r.pixels);
  const fresh = rows.filter(r => r.status === "new");
  const unchanged = rows.filter(r => !r.pixels && r.status === "pass");
  const image = (file, alt) => `<img alt="${alt}" src="data:image/png;base64,${images.get(file).toString("base64")}">`;
  const pair = (row, files) => files.map((file, i) => {
    const side = i ? "After" : "Before";
    return `<figure><figcaption>${side}</figcaption>${image(file, title(row) + " " + side)}</figure>`;
  }).join("");
  return `<!doctype html><html lang="en"><meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
<title>Visual review</title>
<style>
:root{color-scheme:light dark;font:15px/1.5 system-ui;--line:light-dark(#d1d9e0,#3d444d)}
body{max-width:1280px;margin:auto;padding:clamp(12px,3vw,32px)}
h1,h2,p,figure{margin:0} h1{font-size:24px} h2{font-size:18px;margin-bottom:12px}
section,details{border-top:1px solid var(--line);padding:20px 0;margin-top:16px}
img{max-width:100%;display:block;margin:auto}figcaption{font-size:13px;font-weight:600;text-align:center;margin-bottom:8px}
.pair{display:grid;grid-template-columns:repeat(2,minmax(0,1fr));gap:12px}
.focus{max-width:640px;margin:14px auto 20px}.focus img{border:1px solid var(--line);border-radius:6px;box-sizing:border-box}
.full{margin-top:12px}.full img{width:100%}label,summary{cursor:pointer;font-weight:600}label{margin-right:12px}
.before:checked~.full figure:nth-child(2),.after:checked~.full figure:first-child{display:none}
.before:checked~.full,.after:checked~.full{display:block}
.slide,.slide+label,.divider,.split-labels{display:none}
.interactive .slide,.interactive .slide+label{display:inline-block}
.slide:checked~.split-labels{display:flex;justify-content:space-between;margin-top:12px;font-weight:600}
.slide:checked~.full{display:grid;grid-template-columns:1fr;--split:50%;position:relative;isolation:isolate}
.slide:checked~.full figcaption{display:none}
.slide:checked~.full figure{grid-area:1/1}
.slide:checked~.full figure:nth-child(2){clip-path:inset(0 0 0 var(--split))}
.slide:checked~.full .divider{display:block;position:absolute;inset:0;width:100%;height:100%;margin:0;opacity:0;cursor:ew-resize;touch-action:pan-y}
.slide:checked~.full:focus-within{outline:3px solid #3984ff;outline-offset:2px}
.slide:checked~.full::before,.slide:checked~.full::after{content:"";position:absolute;left:var(--split);background:#1259c3;pointer-events:none;z-index:1}
.slide:checked~.full::before{inset-block:0;width:2px;box-shadow:0 0 0 1px white}
.slide:checked~.full::after{content:"↔";left:clamp(18px,var(--split),calc(100% - 18px));color:white;top:50%;transform:translate(-50%,-50%);border:2px solid white;border-radius:50%;text-align:center;width:32px;line-height:32px;font-size:21px}
@media(max-width:580px){.full{grid-template-columns:1fr}label{margin-right:6px;font-size:13px}}
</style>
<h1>Visual review · ${head.slice(0, 7)}</h1>
<p>${changed.length} changed · ${fresh.length} new · ${unchanged.length} unchanged</p>
${changed.map((row, i) => `<section><h2>${title(row)} · ${row.pixels.toLocaleString("en-US")} changed pixels</h2>
${row.description ? `<p>${row.description}</p>` : ""}
<div class="pair focus">${pair(row, row.details)}</div>
${["Both","Before","After","Slide"].map(side => `<input type="radio" class="${side.toLowerCase()}" id="${side}${i}" name="view${i}" ${side === "Both" ? "checked" : ""}><label for="${side}${i}">${side}</label>`).join("")}
<div class="split-labels"><span>Before</span><span>After</span></div>
<div class="pair full">${pair(row, row.files)}<input class="divider" type="range" value="50" aria-label="${title(row)} · percentage of before image visible"></div></section>`).join("")}
${fresh.map(row => `<section><h2>New · ${title(row)}</h2>${image(row.files[0], title(row))}</section>`).join("")}
${unchanged.length ? `<details><summary>Unchanged views (${unchanged.length})</summary><ul>${unchanged.map(row => `<li>${title(row)}</li>`).join("")}</ul></details>` : ""}
<script>
for (const slider of document.querySelectorAll(".divider")) {
  const update = () => slider.parentElement.style.setProperty("--split", slider.value + "%");
  slider.addEventListener("input", update);
  update();
}
document.documentElement.classList.add("interactive");
</script>
</html>`;
}

function putGallery(route, payload) {
  const args = ["api", route, "-X", "PUT", "-H", "X-GitHub-Api-Version: 2026-03-10", "--input", "-"];
  return JSON.parse(execFileSync("gh", args, {
    input: JSON.stringify(payload), timeout: 10000, maxBuffer: 8 << 20, stdio: ["pipe", "pipe", "pipe"],
  }));
}

export function withGallery(body, data, put = putGallery) {
  const { repo, pr, head, images, mode } = data;
  if (mode !== "auto" || !images.size) return body;
  try {
    // Bound the extra copy before encoding. Large comparisons stay in the comment.
    if ([...images.values()].reduce((n, png) => n + png.length, 0) > (3 << 20)) return body;
    const result = put(`repos/${repo}/pulls/${pr}/artifacts/ci-kit-visuals`, {
      type: "embedded_html", commit_oid: head, body: gallery(data),
    });
    if (result.commit_oid !== head || !Number.isSafeInteger(result.number) || result.number <= 0) return body;
    const link = `[Open comparison gallery](https://github.com/${repo}/pull/${pr}/artifacts/${result.number})`;
    return body.replace("### Visual review", "### Visual review\n\n" + link);
  } catch (error) {
    const status = /HTTP (\d{3})/.exec(String(error.stderr ?? ""))?.[1];
    console.log(`PR gallery unavailable${status ? " (HTTP " + status + ")" : ""}. Keeping screenshots in the comment.`);
    return body;
  }
}

function api(route, body, method = "POST") {
  const args = ["api", `repos/${process.env.GITHUB_REPOSITORY}/${route}`];
  if (body) args.push("-X", method, "--input", "-");
  return JSON.parse(execFileSync("gh", args, { input: JSON.stringify(body), maxBuffer: 8 << 20 }));
}

// The site project watches every branch and resolves config relative to
// site/. Supply that directory and disable deployment in the snapshot itself.
// Never copy website code or project settings from a PR into this branch.
export function publish(images, pr, head, request = api) {
  const tree = [{
    path: "site/vercel.json", mode: "100644", type: "blob",
    content: JSON.stringify({ git: { deploymentEnabled: { [branch]: false } } }) + "\n",
  }];
  const root = sha => `https://raw.githubusercontent.com/${process.env.GITHUB_REPOSITORY}/${sha}`;
  for (const [path, data] of images) {
    const { sha } = request("git/blobs", { content: data.toString("base64"), encoding: "base64" });
    tree.push({ path, mode: "100644", type: "blob", sha });
  }
  const snapshot = request("git/trees", { tree });
  const ref = `heads/${branch}`;
  for (let attempt = 0; ; attempt++) {
    const parent = request(`git/matching-refs/${ref}`).find(r => r.ref === "refs/" + ref);
    // Reuse the immutable snapshot when a nonvisual push changes nothing.
    if (parent && request("git/commits/" + parent.object.sha).tree.sha === snapshot.sha) {
      return root(parent.object.sha);
    }
    const { sha } = request("git/commits", {
      message: `Visual review for PR #${pr} at ${head.slice(0, 7)}`,
      tree: snapshot.sha, parents: parent ? [parent.object.sha] : [],
    });
    try {
      if (parent) request("git/refs/" + ref, { sha, force: false }, "PATCH");
      else request("git/refs", { ref: "refs/" + ref, sha });
      return root(sha);
    } catch (error) {
      if (attempt >= 2) throw error;
    }
  }
}

function main() {
  const { PR_NUMBER: pr, HEAD_SHA: head, GITHUB_REPOSITORY: repo, GITHUB_RUN_ID: id, CAPTURE_RESULT } = process.env;
  const run = `https://github.com/${repo}/actions/runs/${id}`;
  const current = () => {
    const pull = api("pulls/" + pr);
    return pull.state === "open" && pull.head.sha === head && pull.head.repo.full_name === repo;
  };
  if (!current()) return;
  const route = `issues/${pr}/comments`;
  let prior;
  for (let page = 1; !prior; page++) {
    const batch = api(`${route}?per_page=100&page=${page}`);
    prior = batch.find(c => c.user.login === "github-actions[bot]" && c.body.startsWith(marker));
    if (batch.length < 100) break;
  }
  let body = `${marker}\n## Visual review · ${head.slice(0, 7)}\n\nComparison incomplete. [Inspect the run](${run}).`;
  try {
    if (CAPTURE_RESULT !== "success") return;
    const { rows, images } = collect(head);
    const hash = createHash("sha256").update(JSON.stringify(rows));
    for (const data of images.values()) hash.update(data);
    const root = images.size ? publish(images, pr, head) : "";
    body = comment({ head, run, rows, root, digest: hash.digest("hex"), previous: prior?.body });
    body = withGallery(body, { head, repo, pr, rows, images, mode: process.env.CI_KIT_PR_ARTIFACTS });
  } finally {
    if (current()) {
      if (prior) api("issues/comments/" + prior.id, { body }, "PATCH");
      else api(route, { body });
    }
  }
}

if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href) main();
