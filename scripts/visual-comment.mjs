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
  for (const choice of ["Approve visuals", "Request visual changes"]) {
    const checked = previous.includes(stamp) && previous.includes(`- [x] ${choice}`);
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
.focus{max-width:640px;margin:0 auto 20px}.focus img{border:1px solid var(--line);border-radius:6px;box-sizing:border-box}
.full{margin-top:12px}.full img{width:100%}label,summary{cursor:pointer;font-weight:600}label{margin-right:12px}
.before:checked~.full figure:last-child,.after:checked~.full figure:first-child{display:none}
.before:checked~.full,.after:checked~.full{display:block}
@media(max-width:580px){.full{grid-template-columns:1fr}label{margin-right:6px;font-size:13px}}
</style>
<h1>Visual review · ${head.slice(0, 7)}</h1>
<p>${changed.length} changed · ${fresh.length} new · ${unchanged.length} unchanged</p>
${changed.map((row, i) => `<section><h2>${title(row)} · ${row.pixels.toLocaleString("en-US")} changed pixels</h2>
<div class="pair focus">${pair(row, row.details)}</div>
${["Both","Before","After"].map(side => `<input type="radio" class="${side.toLowerCase()}" id="${side}${i}" name="view${i}" ${side === "Both" ? "checked" : ""}><label for="${side}${i}">${side}</label>`).join("")}
<div class="pair full">${pair(row, row.files)}</div></section>`).join("")}
${fresh.map(row => `<section><h2>New · ${title(row)}</h2>${image(row.files[0], title(row))}</section>`).join("")}
${unchanged.length ? `<details><summary>Unchanged views (${unchanged.length})</summary><ul>${unchanged.map(row => `<li>${title(row)}</li>`).join("")}</ul></details>` : ""}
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

// Each commit contains only this review's PNGs. Immutable URLs keep older
// PRs readable. A concurrent push cannot overwrite the branch history.
function publish(images, pr, head) {
  const tree = [];
  for (const [path, data] of images) {
    const { sha } = api("git/blobs", { content: data.toString("base64"), encoding: "base64" });
    tree.push({ path, mode: "100644", type: "blob", sha });
  }
  const snapshot = api("git/trees", { tree });
  const ref = `heads/${branch}`;
  for (let attempt = 0; ; attempt++) {
    const parent = api(`git/matching-refs/${ref}`).find(r => r.ref === "refs/" + ref);
    const { sha } = api("git/commits", {
      message: `Visual review for PR #${pr} at ${head.slice(0, 7)}`,
      tree: snapshot.sha, parents: parent ? [parent.object.sha] : [],
    });
    try {
      if (parent) api("git/refs/" + ref, { sha, force: false }, "PATCH");
      else api("git/refs", { ref: "refs/" + ref, sha });
      return `https://raw.githubusercontent.com/${process.env.GITHUB_REPOSITORY}/${sha}`;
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
