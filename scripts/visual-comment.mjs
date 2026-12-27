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
  } finally {
    if (current()) {
      if (prior) api("issues/comments/" + prior.id, { body }, "PATCH");
      else api(route, { body });
    }
  }
}

if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href) main();
