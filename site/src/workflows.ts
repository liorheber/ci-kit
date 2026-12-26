import { ACTION_REF } from "./data";

export const PATTERN = /console\.log\(/;
export const MESSAGE = "Remove the debug log.";
export const LINT_RULE = `version: 1
forbidden:
  - id: no-debug-log
    paths: ['**/*.ts']
    pattern: '${PATTERN.source}'
    message: ${MESSAGE}`;

export const methods = ["GitHub Actions", "Local CLI", "Coding agents"] as const;
export type Method = (typeof methods)[number];

export const tools = [
  { name: "pr-brief", summary: "Summarize the pull request" },
  { name: "jev-lint", summary: "Flag new debug logs" },
  { name: "visual-diff", summary: "Compare Storybook screenshots" },
] as const;
export type Check = (typeof tools)[number]["name"];
export const defaults: Check[] = ["pr-brief", "jev-lint"];

const checkout = `    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4
        with:
          fetch-depth: 0
          persist-credentials: false`;

// Only interpolate simple branch names into shell and workflow snippets.
export function validBranch(branch: string) {
  if (!branch) return true;
  return (
    !branch.startsWith("origin/") &&
    !branch.startsWith("refs/") &&
    branch !== "HEAD" &&
    !branch.includes("..") &&
    branch
      .split("/")
      .every((part) => /^[A-Za-z0-9_][A-Za-z0-9._-]*$/.test(part) && !part.endsWith(".") && !part.endsWith(".lock"))
  );
}

export function workflow(checks: Check[], branch = "") {
  if (!validBranch(branch)) throw new Error("Invalid base branch");
  const base = branch ? "refs/remotes/origin/" + branch : "";
  const override = base ? "\n        with:\n          base: " + base : "";
  const review = checks.filter((name) => name !== "visual-diff");
  const jobs = [];
  if (review.length) {
    jobs.push(`  review:
${checkout}
${review.map((name) => `      - uses: liorheber/ci-kit/actions/${name}@${ACTION_REF}${override}`).join("\n")}`);
  }
  if (checks.includes("visual-diff")) {
    jobs.push(`  screenshots:
${checkout}
      - uses: actions/setup-node@v4
        with:
          node-version: 22
      - name: Build base Storybook
        env:
          BASE_REF: ${base || "refs/remotes/origin/${{ github.base_ref }}"}
        run: |
          git worktree add --detach "$RUNNER_TEMP/base" "$BASE_REF"
          cd "$RUNNER_TEMP/base"
          npm ci
          npm run build-storybook -- --output-dir "$GITHUB_WORKSPACE/storybook-base"
      - name: Build head Storybook
        run: |
          npm ci
          npm run build-storybook -- --output-dir storybook-head
      - uses: liorheber/ci-kit/actions/visual-diff@${ACTION_REF}
        with:
          ${base ? "base: " + base + "\n          " : ""}base-dir: storybook-base
          head-dir: storybook-head
      - uses: actions/upload-artifact@v4
        if: always()
        with:
          name: visual-diff
          path: .visual-diff/
          include-hidden-files: true`);
  }
  return `name: PR checks
on: pull_request
permissions:
  contents: read
  pull-requests: write
jobs:
${jobs.join("\n\n")}`;
}

// A clone normally records origin's default branch. Also support local-only repos.
export function selectBase(branch = "") {
  if (!validBranch(branch)) throw new Error("Invalid base branch");
  const candidates = branch ? `origin/${branch} ${branch}` : "origin/main origin/master main master";
  return `for base in ${candidates}; do
  git rev-parse --verify --quiet "$base^{commit}" >/dev/null && break
done`;
}

function command(name: Check) {
  return name === "visual-diff"
    ? 'ci-kit visual-diff --json --dry-run --base "$base" --head-dir storybook-head'
    : `ci-kit ${name} --json --base "$base"`;
}

export function terminal(checks: Check[], branch = "") {
  const commands = [selectBase(branch)];
  for (const name of checks) {
    if (name === "visual-diff") {
      commands.push("npm ci", "npm run build-storybook -- --output-dir storybook-head");
    }
    commands.push(command(name));
  }
  return commands.join("\n");
}

function instructions(checks: Check[], branch: string) {
  const tips = {
    "pr-brief": "Use brief.groups and brief.risks to plan the review.",
    "jev-lint": "Report rule_id, file, line when present, and message.",
    "visual-diff": "Report selected story IDs. This dry run skips screenshots.",
  };
  return `## Pull request review

Review the current checkout from the repository root.
${branch ? "Set base to origin/" + branch + " or its local branch " + branch + "." : "Set base to the PR target, otherwise use the available main or master branch. Prefer origin refs."}
Read each command’s schema before running it.
Parse JSON and keep stderr separate from stdout.

${checks
  .map(
    (name, i) => `${i + 1}. Read \`ci-kit schema ${name}\`.
   ${name === "visual-diff" ? "If storybook-head exists, run" : "Run"} \`${command(name)}\`.
   ${tips[name]}`,
  )
  .join("\n")}

On exit 1, summarize the findings from the report.
On exit 2, report the error and mark the check incomplete.`;
}

export function setupFile(method: Method, checks: Check[], branch = "") {
  if (!validBranch(branch)) throw new Error("Invalid base branch");
  switch (method) {
    case "GitHub Actions":
      return { title: ".github/workflows/ci-kit.yml", code: workflow(checks, branch) };
    case "Local CLI":
      return { title: "Terminal", code: terminal(checks, branch) };
    case "Coding agents":
      return { title: "AGENTS.md", code: instructions(checks, branch) };
  }
}
