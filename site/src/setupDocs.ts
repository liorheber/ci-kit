import type { Doc } from "./docs";
import { agentGuide, agentSkill, setupPrompt, sourceInstall } from "./onboarding";
import { agentRules, reviewPrompt, toolPrompts } from "./agents";
import { ACTION_REF, DOWNLOAD, INSTALL, SOURCE, RELEASE, SITE } from "./data";
import { DOCTOR_INVESTIGATE } from "./doctor";
import { localChecks, terminal, firstRun } from "./workflows";

export const setupDocs: Doc[] = [
  {
    id: "configuration",
    title: "Configuration",
    summary: "Use .ci-kit.yml at the repository root to select lint presets, define your own rules and map changed files to Storybook stories.",
    tip: "If a rule shows “skipped” with the reason “out_of_scope”, check its file patterns against the paths in your diff.",
    sections: [
      {
        title: "Choose a config file",
        blocks: [
          "Lint uses the first policy it finds. In order, it checks `.ci-kit.yml`, `.ci-kit.yaml`, `.github/jev-lint.yml`, `.github/jev-lint.yaml`, `.github/repo-rules.yml`, `.github/repo-rules.yaml` and `jev-lint.yml`. Include the [presets](/docs/configuration#choose-presets) you want to keep. The starter workflow applies its temporary five-preset policy only when none of these files exist. Use `--config` to select a file explicitly. Replace `origin/main` with the PR target.",
          {
            title: "Terminal",
            code: "ci-kit lint --base origin/main --offline --explain --json --config .ci-kit.yml",
          },
          "The top-level [license policy](/docs/license#define-a-policy) checks dependency terms independently of Lint.",
          "The [test_check section](/docs/test-check#choose-what-runs) sets how Test Check runs new tests.",
          "[Prove](/docs/prove#choose-inputs-and-limits) uses CLI flags and JSONL inputs. It reads no YAML policy.",
          "To generate a project policy, [preview setup](/docs/cli#initialize-a-repository). The new installer respects legacy paths and detects nested apps. Compare the resulting presets with the temporary defaults before committing.",
          `[Repository config](${SOURCE}/.ci-kit.yml) · [Full policy example](/docs/lint#weight-the-evidence) · [Migration guide](${SOURCE}/docs/lint.md#migration)`,
        ],
      },
      {
        title: "Validate your YAML",
        aliases: "JSON Schema YAML Language Server --validate-config",
        blocks: [
          "Use the [v0.5.0 release](/docs/cli#initialize-a-repository) locally and in CI. Older binaries including v0.4.0 can ignore new policy keys. Check the workflow version before sharing model input.",
          { title: "Terminal", code: "ci-kit lint --validate-config --json\nci-kit schema config > ci-kit.schema.json" },
          "Validation checks the YAML structure, rule targets, regular expressions and thresholds offline without Git. Invalid policies return exit 2 with an error on stderr. Run this step before lint in CI.",
          "New policies from `ci-kit init` link the schema automatically. For a local copy, export the schema next to the YAML as shown above and add `# yaml-language-server: $schema=./ci-kit.schema.json` as the first line.",
        ],
      },
      {
        title: "Choose files and ignore paths",
        aliases: "file_types paths exclude ignore node_modules targets import_pattern",
        blocks: [
          "Use top-level `ignore` to skip files for every lint rule, including model requests and companion checks. A bare directory name matches at any depth. Use `exclude` globs to skip paths for one rule.",
          {
            title: ".ci-kit.yml",
            code: `ignore: [node_modules, dist, "**/*.min.js"]
presets: [typescript]
targets:
  ts-no-moment:
    paths: ["**/*.{ts,tsx,js,jsx,mts,cts,mjs,cjs,vue,svelte}"]
limits:
  - id: api-size
    paths: ["api/**"]
    file_types: [py, pyi]
    exclude: ["**/fixtures/**"]
    max_lines: 400`,
          },
          "Every rule accepts `paths`, `file_types` and `exclude`. A file must match both lists when paths and extensions are set. Use `**/Dockerfile` for an extensionless name anywhere. The `targets` block replaces a preset rule’s selection while preserving its logic.",
          "For model rules, `when_changed` controls activation. Use file filters to restrict evidence. Rules with different file selections use separate requests. Check `ignored_files` and `trace[]` with `--offline --explain --json`.",
          `[All matching rules and examples](${SOURCE}/docs/lint.md#choose-checks-from-changed-files) · [Policy schema](${SOURCE}/internal/config/ci-kit.schema.json)`,
        ],
      },
      {
        title: "Choose presets",
        blocks: [
          "Combine presets in a list. This example keeps the TypeScript checks but allows an existing dependency on Moment.",
          {
            title: ".ci-kit.yml",
            code: `version: 1
presets: [typescript, security, ci-workflows]
disable: [ts-no-moment]`,
          },
          {
            headers: ["Preset", "Scope"],
            rows: [
              ["`typescript`", "JavaScript and TypeScript imports, debugging statements and file length"],
              ["`go`", "Go imports and library code"],
              ["`security`", "Potential credentials in new code"],
              ["`migrations`", "Schema changes in database migrations"],
              ["`ci-workflows`", "Changes to GitHub Actions workflows"],
            ],
          },
        ],
      },
      {
        title: "Require a companion change",
        blocks: [
          "Use `pairs` to ask for documentation when a command changes. The rule below warns when a pull request touches `cmd/` without also changing the README or a file under `docs/`.",
          {
            title: ".ci-kit.yml",
            code: `pairs:
  - id: cli-docs
    when_changed: ["cmd/**"]
    require_changed: ["README.md", "docs/**"]
    severity: warning
    message: Update the CLI docs with this command change.`,
          },
          "Use `forbidden` for patterns on added lines, `layers` to restrict imports, or `limits` to cap the size of a changed file. See [Lint](/docs/lint) for a custom rule and [Visual diff](/docs/visual-diff) for `visual_diff.stories` mappings.",
        ],
      },
    ],
  },
  {
    id: "cli",
    title: "Local CLI",
    summary: "Install ci-kit on macOS, Linux or Windows. From your repository root, preview the workflow and policy files before writing anything.",
    tip: "If the preview says “keep”, your existing file wins. Check it locally because the preview shows the proposed template.",
    sections: [
      {
        title: "Initialize a repository",
        aliases: "ci-kit init --dry-run setup preview --offline --ai",
        blocks: [
          "Use [ci-kit v0.5.0 or later](/docs/cli#install-locally) to generate PR checks and a project policy. The CLI supports previewing changes and switching modes. To build from source instead, run this in a trusted checkout with Go 1.22.2 or later.",
          { title: "In the ci-kit source checkout", code: sourceInstall },
          "Put the installed binary on your PATH. Return to the repository you want to set up. Check that `ci-kit schema init` lists `--dry-run`, then preview without writing files.",
          { title: "In the target repository", code: "ci-kit schema init\nci-kit init --dry-run --json" },
          "Check `detected` and `presets` against the project. Each `files[].action` is `create`, `keep` or `replace`. The `preview` shows the proposed template, even for files marked `keep`. Inspect existing files locally. Read `suggestions[]` for optional checks. [See a setup example](/#start/cli).",
          { title: "Apply in the target repository", code: "ci-kit init" },
          "Plain init preserves existing AI settings. The CLI keeps modified workflows and legacy policies. Check existing CI scripts for duplicate jobs and merge missing checks by hand. Review the diff before committing. Beware that `--force` can overwrite your work, including a customized policy.",
          "For an unchanged starter workflow, choose one mode below. First review [provider data and charges](/docs#how-providers-are-chosen). Adding `--dry-run --json` previews the switch. With `--ai`, `local_providers` reflects your local shell only. GitHub resolves its own secrets on each run.",
          { title: "Opt in on trusted PRs", code: "ci-kit init --ai" },
          { title: "Turn model calls off", code: "ci-kit init --offline" },
          "Check the plan for `keep` before assuming a custom workflow has changed. This mode switch is separate from [CI Doctor](/docs/ci-doctor#set-up-the-watchdog).",
        ],
      },
      {
        title: "Install locally",
        blocks: [
          `Choose a [${ACTION_REF} release executable](${RELEASE}) for your platform. Verify its SHA-256 against [checksums.txt](${DOWNLOAD}/checksums.txt) before running it. On macOS or Linux make the download executable and rename it to ` +
            "`ci-kit`. On Windows use `ci-kit.exe`.",
          {
            headers: ["Platform", "x64", "Arm64"],
            rows: [
              ["Linux", "linux"],
              ["macOS", "darwin"],
              ["Windows", "windows"],
            ].map(([label, os]) => [
              label,
              ...["amd64", "arm64"].map(
                (arch) => `[${arch}](${DOWNLOAD}/ci-kit_${os}_${arch}${os === "windows" ? ".exe" : ""})`,
              ),
            ]),
          },
          `The [Bash installer](${INSTALL}.sh) and [PowerShell installer](${INSTALL}.ps1) verify the download. Review the script before running it. Add the printed directory to your PATH or set ` +
            "`CI_KIT_INSTALL_DIR` first.",
          {
            title: "Linux and macOS · Bash",
            code: `curl -fsSL ${INSTALL}.sh -o install-ci-kit.sh
CI_KIT_VERSION=${ACTION_REF} sh install-ci-kit.sh`,
          },
          {
            title: "Windows · PowerShell",
            code: `Invoke-WebRequest ${INSTALL}.ps1 -OutFile install-ci-kit.ps1
.\\install-ci-kit.ps1 -Version ${ACTION_REF}
& "$HOME\\.local\\bin\\ci-kit.exe" version`,
          },
          "These downloads install the release. To generate a workflow, [preview the setup](/docs/cli#initialize-a-repository). [Tagged actions](/docs#add-the-workflow) install their own verified executable without Go.",
        ],
      },
      {
        title: "Compare your branch",
        blocks: [
          "Run these from your repository. The example looks for `main` or `master`, preferring remote tracking branches. For a custom base, pass `--base` to each command. The comparison starts at the common ancestor of the base and head commits, so commit the files you want to check first.",
          {
            title: "Terminal",
            code: terminal(localChecks),
          },
          {
            headers: ["Flag", "Purpose"],
            rows: [
              [
                "`--base`",
                "Override the comparison base. Without this flag the CLI defaults to `origin/main` locally. Use `--base origin/master` if your repo uses `master`.",
              ],
              ["`--head`", "Select the commit under review. Defaults to `HEAD`."],
              ["`--cwd`", "Run against a different checkout."],
              ["`--json`", "Emit one JSON report for a script or [coding agent](/docs/agents)."],
            ],
          },
          "Before running local checks with a new policy, [validate the YAML](/docs/configuration#validate-your-yaml) using `ci-kit lint --validate-config --json`.",
          "Run [License](/docs/license#build-from-source) on the working tree. Add `--base` to limit it to dependency changes.",
          "Use [Test Check](/docs/test-check) to run new tests on the old code. Preview first, because the full check executes them.",
          "Use [Prove](/docs/prove) to compare behavior on two exact commits. Preview first. Execution requires a sandbox or explicit trust.",
          "For screenshots, follow the [Storybook setup](/docs/visual-diff). To preview commands and their output fields, run `ci-kit schema`.",
        ],
      },
      {
        title: "Investigate a run",
        blocks: [
          "Pass [CI Doctor](/docs/ci-doctor) a GitHub Actions run or job URL. Both inspect the latest attempt of the whole run. With an authenticated GitHub CLI session, use a token with Actions read access.",
          {
            title: "Terminal",
            code: `export GH_TOKEN="$(gh auth token)"
ci-kit ci-doctor --json --run https://github.com/OWNER/REPO/actions/runs/123`,
          },
          "Replace the example URL with your own. Without GitHub access, [try a saved log](/docs/ci-doctor#try-it-offline).",
          "For a trusted run, set your [provider environment variables](/docs/ci-doctor#choose-providers) and grant `contents: read`. This example includes matching history and a short source excerpt. Review [what leaves the repository](/docs/ci-doctor#data-shared-with-providers) first.",
          { title: "Terminal", code: DOCTOR_INVESTIGATE },
          "Replace `OWNER/REPO` and `123` with your repository and run ID. Inspect `analysis.diagnosis`, `analysis.scores` and provider errors alongside `decision` and `action`. The command is read-only. See [repository memory](/docs/ci-doctor#repository-memory) to record outcomes.",
        ],
      },
      {
        title: "Prepare release notes",
        blocks: [
          "Fetch full history and tags. Replace `v1.2.0` with the previous tag on the first-parent history of your release branch.",
          { title: "Customer notes", code: "ci-kit release --since v1.2.0 --audience customers --markdown" },
          "A draft warning means readers still need guidance or the review is incomplete. [Check the evidence](/docs/release#resolve-a-blocker) before sharing.",
        ],
      },
      {
        title: "Handle exit codes",
        blocks: [
          {
            headers: ["Code", "Meaning", "Next step"],
            rows: [
              ["`0`", "Command succeeded", "Read the report for warnings or release blockers."],
              ["`1`", "Check failed", "Inspect findings, failed comparisons, missing story matches or blocked releases."],
              ["`2`", "Configuration or runtime error", "Read stderr. Check Git refs, config syntax and input paths."],
            ],
          },
          "A [Release preview](/docs/release#read-the-json) can exit `0` with blockers. Check `quality.ready`. With `--check` or `--draft`, blockers or no entries cause exit `1`. Keep stdout on both codes. An error exits `2` and goes to stderr.",
          "For [Prove](/docs/prove#read-the-json), exit `1` means a confirmed difference. An incomplete comparison can return `2` with a report on stdout.",
          "For ci-doctor, a history listing or successful run exits `0`. A failure log or any other run state exits `1`, even after a retry request or draft PR. Input and runtime errors exit `2`. In GitHub Actions, a completed diagnosis passes the ci-doctor step and preserves the original job failure.",
          "If a branch comparison exits `2`, a shallow checkout may lack the base commit. Fetch the missing branch or use `fetch-depth: 0` in the checkout step.",
        ],
      },
    ],
  },
  {
    id: "agents",
    title: "Coding agents",
    summary: "Give your coding agent the PR target and a read-only ci-kit prompt. It can use JSON reports to trace callers, check tests and explain lint findings.",
    tip: "When lint exits with code 1, keep the JSON on stdout. Your agent can use it to cite the file and line. On exit 2, check stderr.",
    sections: [
      {
        title: "Copy a prompt",
        aliases: "agent review prompt",
        blocks: [
          "[Install ci-kit](/docs/cli#install-locally) where your agent runs. For a failed run, include the GitHub Actions URL and grant Actions read access.",
          "Check the report format first. For example, `brief.review_plan` lists the changes to investigate in priority order.",
          { title: "Inspect the PR Brief schema", code: "ci-kit schema pr-brief" },
          { title: "PR Brief + Lint", code: reviewPrompt, disclosure: "Review a pull request" },
          { title: "CI Doctor", code: toolPrompts["ci-doctor"], disclosure: "Diagnose a failed run" },
          { title: "Visual Diff", code: toolPrompts["visual-diff"], disclosure: "Compare two screenshots" },
          { title: "Lint", code: toolPrompts.lint, disclosure: "Check repo rules" },
          { title: "PR Brief", code: toolPrompts["pr-brief"], disclosure: "Trace a risky change" },
          { title: "Test Check", code: toolPrompts["test-check"], disclosure: "Check that new tests can fail" },
          { title: "License", code: toolPrompts.license, disclosure: "Review dependency terms" },
          { title: "Prove", code: toolPrompts.prove, disclosure: "Preview behavior changes" },
          { title: "Release", code: toolPrompts.release, disclosure: "Check release readiness" },
          `Give your agent the [Markdown guide](${SITE}/docs/agents.md) or [docs index](${SITE}/llms.txt).`,
        ],
      },
      {
        title: "Copy a setup prompt",
        aliases: "agent setup prompt",
        blocks: [
          `Open the target repository in your agent. This prompt follows [AGENTS.md](${agentGuide}) and the [ci-kit skill](${agentSkill}). The [setup preview](/docs/cli#initialize-a-repository) requires v0.5.0 or later. Without it, the agent can inspect CI manually and use the standalone workflow.`,
          { title: "Setup prompt", code: setupPrompt },
          "Review the proposed changes and skipped checks. A lint run with zero rules gives no policy coverage. For future PRs, [add review instructions](/docs/agents#add-repository-instructions).",
        ],
      },
      {
        title: "Discover the commands",
        blocks: [
          "Run `ci-kit schema` to list commands. Add the command name for its flags, JSON fields and exit codes.",
          {
            title: "Terminal",
            code: `ci-kit schema
ci-kit schema pr-brief
ci-kit schema lint
ci-kit schema visual-diff
ci-kit schema ci-doctor
ci-kit schema release`,
          },
          "With the v0.5.0 release, `ci-kit schema config` exports the policy schema. Check `ignored_files` and `trace[].selected_files` with offline lint before sharing model evidence.",
          `Run these examples separately. Use the [sample PNGs](/docs/visual-diff#compare-two-pngs) and your own saved log. Replace v1.2.0 with the previous release tag.`,
          {
            title: "JSON examples",
            code: `${firstRun.lint} --json
${firstRun["pr-brief"]} --json
${firstRun["visual-diff"]} --json
ci-kit ci-doctor --log failed-step.log --json
ci-kit release --since v1.2.0 --check --json`,
          },
        ],
      },
      {
        title: "Add repository instructions",
        blocks: [
          "Append the checks you use to `AGENTS.md`. Adjust the Storybook path to match your build.",
          { title: "AGENTS.md", code: agentRules },
        ],
      },
      {
        title: "Read the report even on failure",
        blocks: [
          "In a shell with automatic error handling, capture the exit status before deciding which stream to read. This example preserves the original status for the caller.",
          {
            title: "Shell script",
            code: `status=0
ci-kit lint --base origin/main --offline --explain --json \\
  > lint.json 2> lint-error.json || status=$?
case "$status" in
  0|1) cat lint.json ;;
  *) cat lint-error.json >&2 ;;
esac
exit "$status"`,
          },
          "For [Prove](/docs/prove#read-the-json), keep stdout even on exit `2`. It may contain a partial comparison.",
          "In a [Release report](/docs/release#read-the-json), `ok` follows the exit status. Inspect `quality.ready` and `quality.blockers` separately before proposing a draft.",
          "A runtime error with `--json` includes `ok`, `command` and `error` on stderr. A failed rule returns the usual `findings` array on stdout. See the [exit code reference](/docs/cli) for details.",
        ],
      },
    ],
  },
];
