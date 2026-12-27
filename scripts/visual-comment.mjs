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
      if (typeof id !== "string" || !["pass", "new", "fail"].includes(status) || !Number.isSafeInteger(pixels) || pixels < 0 ||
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
        const png = pixels ? expected.replace(/\.png$/, ".marked.png") : expected;
        const stat = lstatSync(png);
        if (!stat.isFile() || stat.size > 5000000) {
          throw Error("Unexpected screenshot path or size");
        }
        const data = readFileSync(png);
        if (data.subarray(0, 8).toString("hex") !== "89504e470d0a1a0a") throw Error("Invalid PNG");
        const file = `${label}-${name}.${kind}.png`;
        images.set(file, data);
        row.files.push(file);
      }
    }
  }
  return { rows, images };
}

export function comment({ head, run, rows, root, previous = "", digest }) {
  const changed = rows.filter(row => row.files.length);
  const lines = [marker, `## Visual review · ${head.slice(0, 7)}`, ""];
  if (!changed.length) {
    lines.push(`**No visual changes** across ${rows.length} captures.`);
  } else {
    const fresh = changed.filter(row => row.status === "new").length;
    const stamp = `<!-- reviewed:${head}:${digest} -->`;
    lines.push(`**${changed.length - fresh} changed · ${fresh} new · ${rows.length - changed.length} unchanged**`, "",
      "Choose one for this revision.", "", stamp);
    for (const choice of ["Approve visuals", "Request visual changes"]) {
      const checked = previous.includes(stamp) && previous.includes(`- [x] ${choice}`);
      lines.push(`- [${checked ? "x" : " "}] ${choice}`);
    }
    const title = row => {
      const labels = { "ci-doctor": "CI Doctor", "pr-brief": "PR Brief", "setup-form": "Setup", "visual-diff": "Visual Diff" };
      const key = row.name.replace(/^tools--/, "");
      const name = labels[key] ?? key[0].toUpperCase() + key.slice(1);
      return row.label === "Storybook" ? name : name + (row.label === "Site-390" ? " · Mobile" : " · Desktop");
    };
    const picture = (file, alt) => `[![${alt}](${root}/${file})](${root}/${file})`;
    if (changed.length > fresh) {
      lines.push("", "Pink outlines mark the largest changed regions on both images. Select an image for full size.");
      for (const row of changed.filter(row => row.status !== "new")) {
        const name = title(row);
        lines.push("", `### ${name} · ${row.pixels.toLocaleString("en-US")} changed pixels`, "",
          "| Before | After |", "| --- | --- |",
          `| ${picture(row.files[0], name + " before")} | ${picture(row.files[1], name + " after")} |`);
      }
    }
    if (fresh) {
      const added = changed.filter(row => row.status === "new");
      lines.push("", "### New views", "", "These are the first captures. Select an image for full size.");
      for (let i = 0; i < added.length; i += 2) {
        const pair = added.slice(i, i + 2);
        lines.push("", "| " + pair.map(title).join(" | ") + " |", "|" + " --- |".repeat(pair.length),
          "| " + pair.map(row => picture(row.files[0], title(row))).join(" | ") + " |");
      }
    }
  }
  lines.push("", `[Workflow run](${run})`);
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
