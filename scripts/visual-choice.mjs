// Runs from the default branch. Never load code from the PR or interpolate
// comment text into a shell command. Only reconcile the bot's two task boxes.
import { execFileSync } from "node:child_process";
import { readFileSync } from "node:fs";
import { pathToFileURL } from "node:url";

const tasks = /<!-- reviewed:([a-f0-9]{40}):([a-f0-9]{64}) -->\n\n- \[([ xX])\] Approve visuals\n- \[([ xX])\] Request visual changes\s*$/;

export function reconcile(event, api) {
  const { comment, issue, changes } = event;
  if (!issue?.pull_request || !Number.isSafeInteger(issue.number) || !Number.isSafeInteger(comment?.id) ||
      comment.user?.login !== "github-actions[bot]" || !comment.body?.startsWith("<!-- ci-kit:visual-review -->")) return;
  const now = tasks.exec(comment.body.replaceAll("\r\n", "\n"));
  if (!now || now[3] === " " || now[4] === " ") return;
  const old = tasks.exec((changes?.body?.from ?? "").replaceAll("\r\n", "\n"));
  if (!old || now[1] !== old[1] || now[2] !== old[2]) return;

  // A single new tick wins. An ambiguous bulk edit clears both.
  const approve = old[3] === " " && old[4] !== " ";
  const request = old[4] === " " && old[3] !== " ";
  const route = "issues/comments/" + comment.id;
  const pr = api("pulls/" + issue.number);
  if (pr.state !== "open" || pr.head.sha !== now[1] || pr.head.repo?.full_name !== pr.base.repo.full_name) return;
  const current = api(route);
  if (current.user.login !== comment.user.login || current.body !== comment.body) return;
  const body = current.body.replace(/- \[[xX]\] Approve visuals(\r?\n)- \[[xX]\] Request visual changes(\s*)$/,
    `- [${approve ? "x" : " "}] Approve visuals$1- [${request ? "x" : " "}] Request visual changes$2`);
  if (body !== current.body) api(route, { body });
}

if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href) {
  reconcile(JSON.parse(readFileSync(process.env.GITHUB_EVENT_PATH, "utf8")), (path, data) => {
    const args = ["api", "repos/" + process.env.GITHUB_REPOSITORY + "/" + path];
    if (data) args.push("-X", "PATCH", "--input", "-");
    return JSON.parse(execFileSync("gh", args, { input: JSON.stringify(data), maxBuffer: 8 << 20 }));
  });
}
