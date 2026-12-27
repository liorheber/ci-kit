import { agentGuide, agentSkill, providerHelp, setupPrompt, sourceInstall } from "./onboarding";
import { agentRules, reviewPrompt, toolPrompts } from "./agents";
import { ACTION_REF, DOWNLOAD, INSTALL, SOURCE, RELEASE, REPO } from "./data";
import {
  DOCTOR_AI,
  DOCTOR_AI_WATCHDOG,
  DOCTOR_INLINE,
  DOCTOR_INVESTIGATE,
  DOCTOR_OFFLINE,
  DOCTOR_WATCHDOG,
} from "./doctor";
import { LINT_RULE, policy, workflow, visualSteps, defaults, localChecks, terminal, firstRun, type Check } from "./workflows";

import lintReport from "./checkout-lint.json";
import visualReport from "./checkout.json";
import releaseSample from "./release-sample.json";
import { releaseWorkflow } from "./release";

export type Block =
  | { report: { command: string } }
  | string
  | { example: "visual-diff" | "lint" | "pr-brief" | "ci-doctor" | "release" }
  | { code: string; title: string; disclosure?: string }
  | { headers: string[]; rows: string[][] }
  | { list: string[] };

export type Doc = {
  id: string;
  title: string;
  summary: string;
  tip: string;
  sections: { title: string; blocks: Block[]; aliases?: string }[];
};

const providerTable: Block = {
  headers: ["Provider", "Environment variable"],
  rows: [
    ["OpenAI", "`OPENAI_API_KEY`"],
    ["Anthropic", "`ANTHROPIC_API_KEY`"],
    ["TypeSafe", "`TYPESAFE_API_KEY` or `JEV_API_KEY`"],
    ["Vercel AI Gateway", "`AI_GATEWAY_API_KEY`"],
  ],
};

function advice(name: "pr-brief" | "visual-diff") {
  return {
    title: "Optional advice",
    blocks: [
      "Local checks need no model key. Add `--ai` only for trusted reviews. Advice and Jev priority scores never change the gate. Missing keys or failed requests leave the local report intact.",
      name === "pr-brief"
        ? "Providers receive counts and up to ten targets with filtered paths, status, categories, line references and test counts. They receive no raw code, assertions, links, PR text or commit messages. Paths can still be sensitive. An empty plan skips model calls."
        : "Only the first eight over-limit targets contribute measurements, with up to three regions each. Images, names, URLs, paths and error messages stay local. A pass, dry run or capture error alone sends nothing.",
      { title: "Terminal", code: firstRun[name] + " --ai --llm openai --decision-provider typesafe --json" },
      "Choose `--llm auto|openai|anthropic|vercel|off` for advice and `--model` to override its model. Choose `--decision-provider auto|typesafe|vercel|off` for Jev priority and `--decision-model` to override its model. Auto checks keys in the order shown within each role. CI Doctor has separate `--jev` and `--jev-model` flags.",
      providerTable,
      "Inspect `analysis.advice` and `analysis.review_score` alongside the evidence. In Actions, set `ai`, `llm` and `decision-provider` with the corresponding secret inputs. A single Gateway key can cover both roles.",
    ],
  };
}

function automation(name: Check, fields: string) {
  return {
    title: "Read the JSON",
    blocks: [
      { title: "Agent commands", code: "ci-kit schema " + name + "\n" + firstRun[name] + " --json" },
      fields,
      ...(name === "pr-brief" ? [] : [{ report: name === "lint" ? lintReport : visualReport }]),
      "Exit `0` passes. Keep stdout on `1` for findings. On `2` read the JSON error on stderr. [Handle exit codes](/docs/agents#read-the-report-even-on-failure).",
      sources(name),
    ],
  };
}

function sources(name: Check | "ci-doctor") {
  return `[Configure the action](/#start/${name}) · [CLI guide](${SOURCE}/docs/${name}.md) · [Workflow examples](${SOURCE}/actions/${name}/README.md) · [Action inputs](${SOURCE}/actions/${name}/action.yml)`;
}

export const docs: Doc[] = [
  {
    id: "start",
    title: "Getting started",
    summary: "One GitHub Actions workflow reviews pull requests, previews releases and diagnoses failures. No local install or API key required.",
    tip: "Save the workflow in .github/workflows/ci-kit.yml. The first run works even if your repository has no lint policy.",
    sections: [
      {
        title: "Add the workflow",
        aliases: "one file setup copy workflow quick start",
        blocks: [
          "Copy the file from [Setup](/#start) or expand the YAML below. Commit it on your branch and open a pull request. If a workflow already runs either check, merge the missing steps there to avoid duplicate reviews.",
          { title: ".github/workflows/ci-kit.yml", code: workflow(defaults), disclosure: "Show the default workflow" },
          "[PR Brief](/docs/pr-brief) runs first. Reviewers see a summary, priority files and tests to check, even when [Lint](/docs/lint) later flags a violation. Look for changed-line annotations and the run log. On trusted PRs, each action can update one comment.",
          "[Release](/docs/release) previews notes in a separate read-only job so a lint failure cannot skip the preview. It never publishes. Missing guidance and empty notes are advisory unless you enable the release check in Customize.",
          "[CI Doctor](/docs/ci-doctor) runs last on failure in each job. It reads available logs and adds a diagnosis to the job summary. Watching other workflows, recording history and automatic recovery require separate setup.",
          "Lint uses your checked-in policy when present. Otherwise the runner creates a temporary policy with all five presets, `security`, `ci-workflows`, `go`, `typescript` and `migrations`. You can add your own policy later.",
          "The workflow checks out full history without saving credentials. It pins action commits and selects the verified `" + ACTION_REF + "` binary with `version`. Full release tags also install a verified binary without Go. Branches and commit SHAs without a release version build from source with Go 1.22.2 or later. Windows runners need Git Bash.",
          "Use [Customize](/#start) to change the base, pick checks or disable comments. Prefer the command line? [Initialize a repository](/docs/cli#initialize-a-repository) or [copy the setup prompt](/docs/agents#copy-a-setup-prompt).",
        ],
      },
      {
        title: "Control comment writes",
        aliases: "fork Dependabot read-only sticky comments",
        blocks: [
          "The review job requests `contents: read` and `pull-requests: write`. Release uses `contents: read` and `pull-requests: read`. Both jobs use `actions: read` for CI Doctor. PR Brief and Lint enable sticky comments only for same-repository PRs where neither the author nor the triggering actor is Dependabot. Fork and Dependabot PRs still run the workflow without comment writes or model keys. Offline means no model calls. GitHub Actions still fetches the code and executable.",
          'For read-only runs, remove `pull-requests: write`, keep the read permissions, pass `github-token: ""` to PR Brief and set `comment: "false"` on Lint. If you add Visual Diff, an empty `github-token` also skips its comment. Leave fallback token variables unset. The inline CI Doctor and Release actions write job summaries without posting comments.',
          "Keep provider credentials and write tokens out of jobs that run untrusted scripts. [Visual Diff setup](/#start/visual-diff) builds Storybook separately from the comparison.",
        ],
      },
      {
        title: "Show inline images in PR comments",
        aliases: "publish-assets light dark SVG rich reports permissions",
        blocks: [
          "PR Brief, Lint, Release and Visual Diff can embed light and dark SVGs in their comments. The starter workflow uses Markdown. Its v0.4.0 actions predate image publishing.",
          "Use a separate trusted job with pinned source actions, `version: source` and `publish-assets: \"true\"`. Enable comments and grant that job `contents: write` and `pull-requests: write`. Keep PR builds, forks and Dependabot outside the write job.",
          "Images stay in Git history on `ci-kit-reports`. In a public repository, anyone can see file names and screenshot crops. Check the `report-images` output if a comment falls back to Markdown.",
          `[Copy the publishing job](${REPO}/blob/main/docs/reports.md#inline-images) · [See ci-kit's workflow](${REPO}/blob/main/.github/workflows/pr-checks.yml)`,
        ],
      },
      {
        title: "How providers are chosen",
        aliases: "AI provider order GitHub Actions secrets",
        blocks: [
          "Enable `Use AI on trusted PRs` in [Setup](/#start) only if you can share changed lines, file paths, policy questions and limited review metadata. Providers may charge for requests. Replace the workflow at the same path. This switch covers PR Brief and Lint only. Release and CI Doctor use local rules.",
          { title: ".github/workflows/ci-kit.yml", code: workflow(defaults, "", { ai: true }), disclosure: "Show the AI workflow" },
          `Add a repository secret in [Settings → Secrets and variables → Actions](${providerHelp}). GitHub resolves only the named secrets at run time. No YAML edit is needed when you add a key. The website never sees your keys.`,
          {
            headers: ["Role", "First available key"],
            rows: [
              ["Lint decisions", "`AI_GATEWAY_API_KEY` → `TYPESAFE_API_KEY` → `JEV_API_KEY` → `OPENAI_API_KEY` → `ANTHROPIC_API_KEY`"],
              ["PR advice", "`OPENAI_API_KEY` → `ANTHROPIC_API_KEY` → `AI_GATEWAY_API_KEY`"],
              ["Priority scoring", "`TYPESAFE_API_KEY` or `JEV_API_KEY` → `AI_GATEWAY_API_KEY`"],
            ],
          },
          "Each role selects independently. Missing keys skip that role and local checks still run. A failed request does not switch to another provider. PR advice and priority scoring leave the check result unchanged. [Lint decision rules](/docs/lint#connect-a-provider) can block a review.",
          "OpenAI and Anthropic support boolean and weighted boolean questions. TypeSafe and Vercel AI Gateway also support Jev choice and score questions.",
        ],
      },
      {
        title: "Add a first rule",
        blocks: [
          "Optional for the starter workflow. To try the checkout example, save this as `.ci-kit.yml` in your repository root or merge it into your policy. Include any presets you want to keep. Adjust the paths for your project. [Choose presets](/docs/configuration) for other stacks.",
          { title: ".ci-kit.yml", code: LINT_RULE },
        ],
      },
      {
        title: "Try a failing check",
        blocks: [
          {
            list: [
              "With the optional rules above, add `console.log(total)` in `src/checkout/price.ts` where total is in scope. Commit without updating `price.test.ts` and open a draft pull request.",
              "Read the [PR Brief](/docs/pr-brief) in the run log. [Lint](/docs/lint) flags the new log and missing test update.",
              "Remove the log, cover members and guests, run the tests and commit again. Use [Visual Diff](/docs/visual-diff) to check the checkout button.",
            ],
          },
          "[CI Doctor](/docs/ci-doctor) explains failures in the job summary. Add [repository memory](/docs/ci-doctor#repository-memory) to see which fixes worked.",
          "Before you ship, [review release notes](/docs/release) for missing upgrade instructions. Start with a read-only PR preview or compare a range of commits locally.",
        ],
      },
    ],
  },
  {
    id: "visual-diff",
    title: "Visual Diff",
    summary: "Compare PNGs or Storybook builds and see which pixels changed.",
    tip: "Start with the biggest region. Check the full image too. The price change is much smaller than the button shift.",
    sections: [
      {
        title: "Compare two PNGs",
        blocks: [
          "Download [before.png](/checkout/before.png) and [after.png](/checkout/after.png). Run this in their folder with the [CLI](/docs/cli). PNG mode needs neither Chrome nor Git.",
          { title: "Terminal", code: firstRun["visual-diff"] },
          { example: "visual-diff" },
          "Open `.visual-diff/pair.focus.png` for Base, Head and Diff around the largest change. Open `pair.diff.png` for the entire canvas. Pink counts, yellow marks excluded anti-aliasing and gray gives context.",
          "The button moved 36 px right, accounting for 3,875 of 3,990 counted pixels. The total fell from $60 to $54, changing 115 pixels. Twelve anti-aliased pixels were excluded. Verify the member price, restore the intended alignment and capture again at the same viewport, scale and fonts.",
          "A shift requires an isolated foreground, a clear border, equal canvases and an exact translation on the same uniform background. No shift leaves the cause open. Check `size_change` first if dimensions differ. Images align at the top left with transparent padding.",
        ],
      },
      {
        title: "Preview the affected stories",
        blocks: [
          { title: "Terminal", code: "ci-kit visual-diff --dry-run --base origin/main" },
          "A dry run selects targets without Chrome. Supply `--head-dir storybook-head` or `--storybook-index` for your built index. Inspect `changed_ui_files` and `selected`. File globs, imports and explicit story maps determine scope.",
          {
            title: ".ci-kit.yml",
            code: `visual_diff:
  ui_globs: ["**/*.tsx", "**/*.css", "src/checkout/**"]
  stories:
    - files: ["src/checkout/**"]
      ids: ["checkout--*"]
    - files: ["src/ui/Button.tsx"]
      paths: ["/iframe.html?id=button--primary&viewMode=story"]`,
          },
          "Use `--all` to bypass scoping. The default cap is 40 targets. Adjust `--max-stories` and check `omitted_targets`. If UI files changed but nothing matches, the check fails. Check the index, add a map or provide `--fallback-url /checkout`.",
        ],
      },
      {
        title: "Compare two builds",
        blocks: [
          "Build both revisions, then use static directories or running URLs with a local head index. Capture needs Chrome or Chromium. Set `--chrome-path` for a custom executable.",
          {
            title: "Static Storybook",
            code: "ci-kit visual-diff --base origin/main --base-dir storybook-base --head-dir storybook-head",
          },
          {
            title: "Running servers",
            code: `ci-kit visual-diff --base origin/main --storybook-index storybook-head/index.json \\
  --base-url http://localhost:6006 --head-url http://localhost:6007`,
          },
          "A story missing from the base index is `new`. Inspect its head PNG before adopting a baseline. For capture errors, verify the route and rerun. Freeze animations, clocks and test data for repeatable captures.",
        ],
      },
      {
        title: "Read the diff",
        blocks: [
          {
            headers: ["Flag", "Effect per target"],
            rows: [
              ["`--threshold 0.1`", "Default color sensitivity per pixel. Lower it to detect subtler differences."],
              [
                "`--threshold 0 --include-aa`",
                "Count every nonzero measured color difference, including anti-aliased pixels.",
              ],
              ["`--max-diff-pixels 3990`", "Allow 3,990 counted pixels. The sample passes at equality."],
              ["`--max-diff-ratio 0.001`", "Allow 0.1% of the image to change. The sample at 3.314% fails."],
            ],
          },
          "Both allowances default to zero, so a single counted pixel fails. A positive value activates that limit. With two positive limits, exceeding either fails. Equality passes.",
          "Use `--fail-on-diff=false` to report over-limit images without blocking or `--fail-on-no-targets=false` to allow unmatched UI changes. Either condition otherwise exits 1. Capture errors exit 2.",
        ],
      },
      {
        title: "Save screenshots in Actions",
        blocks: [
          "After checkout with `fetch-depth: 0` and both Storybook builds, add these read-only steps. Upload only images safe for artifact readers. [Generate the full job](/#start/visual-diff) or review [comment permissions](/docs#control-comment-writes).",
          { title: "Workflow steps", code: visualSteps().replace(/^      /gm, "") },
        ],
      },
      advice("visual-diff"),
      automation(
        "visual-diff",
        "Read `results[].regions` in descending pixel count, up to five regions. Coordinates start at the top left. Optional `shift` gives `dx` right and `dy` down in pixels. Open `focus_png` and `diff_png` for the crop and full diff. Check `ignored_aa_pixels` and `region_count` for omitted detail.",
      ),
    ],
  },

  {
    id: "lint",
    title: "Lint",
    summary: "Check changed lines against your repository’s rules and see which rules ran.",
    tip: "A green result can include skipped checks. Use --explain to spot a glob that never matched.",
    sections: [
      {
        title: "Flag a new debug log",
        blocks: [
          { title: "Terminal", code: firstRun.lint },
          "Start at the repository root with both commits available. The default head is `HEAD`. Lint compares from the merge base when possible, falling back to the supplied base. The [starter workflow](/docs#add-the-workflow) supplies a temporary policy if needed. The local CLI reads your working tree. If it finds no policy, use [init](/docs/cli#initialize-a-repository) or add [example rules](/docs#add-a-first-rule). A run with zero rules provides no policy coverage.",
          "Use `--config` to try a different policy against the same commits. Use `--offline --markdown` for a local preview. Offline skips model requests. An explicit `--comment` still contacts GitHub.",
        ],
      },
      {
        title: "Follow a finding",
        blocks: [
          { example: "lint" },
          "Remove the log on line 2 of `src/checkout/price.ts`. Add member and guest cases in `src/checkout/price.test.ts`, run the tests and commit both changes. Rerun the command above. A passing pair names the first matching companion as its witness. That proves only that the file changed.",
          'The trace marks violations `matched`, clean evaluations `pass` and ineligible rules `skipped` with a reason. Errors block the check. Use `--fail-on-warning` or `fail-on-warning: "true"` in Actions to block on warnings too.',
        ],
      },
      {
        title: "Weight the evidence",
        blocks: [
          "Use [file types and ignores](/docs/configuration#choose-files-and-ignore-paths) to select the files each check sees. Start with repeated review comments and your `AGENTS.md`. Match new lines with `forbidden`, require companion files with `pairs`, restrict new imports with `layers` and bound whole files at head with `limits`. Reserve model decisions for questions that need judgment. This extended policy adds presets and a rounding check.",
          { title: ".ci-kit.yml", code: policy() },
          "For each inverted question use `1 − score`, then take the weighted average. If rounding scores 0.9 and test evidence scores 0.2, the result is `0.7 × 0.9 + 0.3 × (1 − 0.2) = 0.87`. This policy warns at 0.55 and blocks at 0.85. Check `decision.results` for the individual contributions.",
        ],
      },
      {
        title: "Connect a provider",
        blocks: [
          "With configured decision rules and credentials, lint can send changed paths, statuses, added and removed lines and policy questions, even after a local failure. Questions are batched in groups of up to 64. Use `--offline` for untrusted diffs. Missing keys skip model rules while local checks still run.",
          providerTable,
          "With `--provider typesafe` or `--provider vercel`, Jev supports boolean, choice and score decisions. OpenAI and Anthropic support boolean and weighted boolean decisions. Select them explicitly with `--provider openai` or `--provider anthropic`. Override the model with `--model`.",
          "The flag overrides `decision.provider`, then `CI_KIT_PROVIDER` and `JEV_PROVIDER`. Without a configured provider, plain `ci-kit lint` discovers Gateway then TypeSafe, including the Jev alias. For explicit credentials, name a provider. Use `--api-key-env` only in a trusted command with a variable name you control. Repository YAML cannot select arbitrary runner secrets.",
          {
            title: "Terminal",
            code: "ci-kit lint --base origin/main --provider openai --api-key-env OPENAI_API_KEY --explain",
          },
          "The [AI workflow](/docs#how-providers-are-chosen) resolves a concrete provider for the v0.4.0 action. Broader CLI discovery requires the [current source build](/docs/cli#initialize-a-repository). Use the next command only on trusted changes. It follows the same key order as the AI workflow.",
          { title: "Source build only", code: "ci-kit lint --provider auto --base origin/main --explain" },
          "Keep `auto` in the trusted CLI command. It uses fixed endpoints and rejects `--api-key`, `--api-key-env` and `--base-url`. A failed request never triggers a provider switch.",
          "Custom means a compatible System One or Evaluate decision endpoint. Pass `--provider custom` with a trusted `--base-url` and its own `--api-key-env`. Keep credentials away from untrusted forks.",
          "This read-only step assumes a checked-in policy. Grant `contents: read` and check out with `fetch-depth: 0`. [Lint setup](/#start/lint) includes a temporary fallback policy and lets you [control sticky comments](/docs#control-comment-writes).",
          {
            title: "Workflow step",
            code: `- uses: liorheber/ci-kit/actions/lint@${ACTION_REF}
  with:
    offline: "true"
    explain: "true"
    comment: "false"`,
          },
        ],
      },
      {
        title: "Migration",
        aliases: "jev-lint",
        blocks: [
          "Use `ci-kit lint` and `liorheber/ci-kit/actions/lint@" + ACTION_REF + "` for new integrations. The `jev-lint` command and action, `.github/jev-lint.yml`, `jev` and `jev_rules` still work. Both actions update the same comment.",
          "Rename `jev` to `decision` and `jev_rules` to `decision_rules`. Keep one provider block. Replace legacy `jev_*` JSON fields with the nested `decision` object and `jev-skipped` with the `decision-skipped` action output. Jev remains a model choice.",
          `[Migration guide](${SOURCE}/docs/lint.md#migration) · [Repository policy](${SOURCE}/.ci-kit.yml)`,
        ],
      },
      automation(
        "lint",
        "Use `trace[]` with `--explain` for coverage, reasons and witnesses. Read `findings[]` for rule ID, location, evidence and remediation. Check `decision` for requests, truncation and skip reasons such as `offline`, `missing_api_key` or `no_rules`.",
      ),
    ],
  },
  {
    id: "pr-brief",
    title: "PR Brief",
    summary: "Trace a risky change to its callers and the tests that cover it.",
    tip: "Read the unchanged assertion as a clue. PR Brief doesn’t execute tests.",
    sections: [
      {
        title: "Preview a pull request",
        blocks: [
          { title: "Terminal", code: firstRun["pr-brief"] },
          "Fetch both histories. By default the comparison starts at the merge base of `origin/main` and `HEAD`, or the supplied base if needed. Only committed changes count. Select commits with `--base` and `--head`. Deletion-only hunks link to the base. Other links point to the selected head SHA.",
          {
            title: "Markdown preview",
            code: "ci-kit pr-brief --base origin/main --head HEAD --repo OWNER/REPO --markdown",
          },
          "Replace `OWNER/REPO` with your repository to override GitHub event or origin detection. Use `--title` and `--body` for local PR context. Verify claims in descriptions and commit messages against the code.",
        ],
      },
      {
        title: "Plan the review",
        blocks: [
          { example: "pr-brief" },
          "Check the calculation on line 3, follow `cart.ts:1` and replay the unchanged `price(20) → 20` case. Which customers should pay 18? Verify guests still pay 20, test rounding and run the suite yourself.",
          "Terminal and Markdown show up to three ranked targets. The sample has one changed file. Here’s how the CLI ranked an expanded checkout example with changes to tax and cart logic too.",
          {
            headers: ["Target", "Reason", "Verify"],
            rows: [
              ["`price.ts:3`", "Calculation changed", "Check member eligibility and replay the unchanged test."],
              ["`tax.ts:2`", "Calculation changed", "Check rounding and which callers use the rate."],
              ["`cart.ts:2`", "Behavior change", "Compare valid and failing inputs with the base."],
            ],
          },
          "Expand Why / How to compare intent and linked issues with commits, file groups, blast radius, risk areas and checklist. SQL drops, access controls, migrations, workflow writes and missing test updates can raise priority. Matching is heuristic. Comments can look like changes in behavior.",
        ],
      },
      {
        title: "Trace callers and tests",
        blocks: [
          "Go package imports resolve from the nearest committed `go.mod`. Missing or duplicate module declarations prevent matches. JavaScript and TypeScript aliases use the root `tsconfig.json` or `jsconfig.json`, including `paths`, `baseUrl` and relative `extends`. Dynamic imports, nested configs and indirect tests can be missed.",
          "Test evidence can come from imports, paired filenames and simple named-import assertions. `brief.test_gaps` counts unchanged, removed or unmatched tests as possible gaps. A changed test alone cannot establish coverage. Check `brief.scan_limited` for an incomplete scan and `unknown` statuses.",
        ],
      },
      {
        title: "Post one updated comment",
        blocks: [
          "The [starter workflow](/docs#add-the-workflow) handles both trusted and untrusted PRs. For a job restricted to trusted PRs, grant `contents: read` and `pull-requests: write` and add this step after checkout with `fetch-depth: 0`. New pushes update the same comment. See [read-only setup](/docs#control-comment-writes).",
          {
            title: "Workflow step",
            code: `- uses: liorheber/ci-kit/actions/pr-brief@${ACTION_REF}
  id: brief`,
          },
          "Read `steps.brief.outputs.files`, `steps.brief.outputs.test-gaps` and `steps.brief.outputs.comment` for counts and posting status.",
        ],
      },
      advice("pr-brief"),
      automation(
        "pr-brief",
        "Read `brief.review_plan[]` in order. Each target includes a path, side, reason and suggested check. Follow `callers[]` and `tests[]`, then inspect `test_status`. JSON contains the full plan. A successful brief exits 0 even with test gaps.",
      ),
    ],
  },
  {
    id: "ci-doctor",
    title: "CI Doctor",
    summary: "Find the failed step in GitHub Actions and check which fixes worked before.",
    tip: "A registry 503 usually clears on retry. If two matching retries failed and none passed, I’ll ask you to investigate before trying again.",
    sections: [
      {
        title: "Diagnose one job",
        blocks: [
          "The [one-file workflow](/#start) already includes CI Doctor. For other jobs, add this as the last step of each job you want to investigate. Grant the job `actions: read`. The tagged action installs a verified executable without Go. Windows runners need Git Bash.",
          { title: "Workflow step", code: DOCTOR_INLINE },
          sources("ci-doctor"),
          "Open the job summary for the evidence and a suggested next step. Inline mode is read-only. It checks just this job, preserves its failure and never retries, opens a PR or writes history.",
          "Some logs may still be uploading. If the runner disappears, the last step can’t run at all. Use the [watchdog](/docs/ci-doctor#set-up-the-watchdog) for a complete view. Already have a run link? [Inspect it from your terminal](/docs/cli#investigate-a-run).",
        ],
      },
      {
        title: "Add AI review",
        blocks: [
          "One Vercel AI Gateway key can power both models. Store it in the repository secret `AI_GATEWAY_API_KEY`. Replace the basic step with this one in a trusted job. Grant `actions: read` for logs and `contents: read` for related history.",
          { title: "Workflow step", code: DOCTOR_AI },
          "Inline mode stays read-only. Earlier steps share the runner, so use a separate watchdog for jobs that run untrusted code. Review [what providers receive](/docs/ci-doctor#data-shared-with-providers) before enabling AI.",
          {
            headers: ["Layer", "What it checks"],
            rows: [
              ["Local rules", "Identify known error patterns and decide which actions are eligible."],
              ["LLM", "Explain the likely cause, suggest a specific change and propose a verification step."],
              ["Jev", "Independently score retry safety and the need for a code change."],
            ],
          },
          "Each enabled check must agree with the proposed action. For the LLM, that means recommending the same response. For Jev, it means scoring that response at least 80% and the alternative at most 20%. A strong score can never override local safety rules.",
          "When AI is enabled, missing credentials for a required check, provider failures, insufficient evidence or disagreement send the run to manual review. Model suggestions never run commands, commit code or merge changes.",
        ],
      },
      {
        title: "Choose providers",
        blocks: [
          "Open Diagnose other workflows in [Setup](/#start/ci-doctor) and pick a provider for a copyable example. Use GitHub secrets in Actions or environment variables for the CLI.",
          {
            headers: ["Provider", "Role", "Secret"],
            rows: [
              ["Vercel AI Gateway", "Both", "`AI_GATEWAY_API_KEY`"],
              ["OpenAI", "Diagnosis", "`OPENAI_API_KEY`"],
              ["Anthropic", "Diagnosis", "`ANTHROPIC_API_KEY`"],
              ["TypeSafe", "Jev scoring", "`TYPESAFE_API_KEY` or `JEV_API_KEY`"],
            ],
          },
          "With `--ai`, automatic selection checks OpenAI, Anthropic, then Vercel for diagnosis. For Jev it checks TypeSafe, then Vercel. A single direct key runs just its own role. To require both checks, name both providers.",
          {
            title: "Terminal",
            code: `ci-kit ci-doctor --repo OWNER/REPO --run 123 --ai \\
  --llm anthropic --jev typesafe --json`,
          },
          "Set `--llm` to `openai`, `anthropic` or `vercel`. Set `--jev` to `typesafe` or `vercel`. Both also accept `auto` and `off`. Override model IDs with `--model` and `--jev-model`. The action uses the same names without the leading dashes.",
          "Each role makes at most one request per investigation. A failed request never switches providers. Successful runs and history listings need no model calls.",
        ],
      },
      {
        title: "Data shared with providers",
        blocks: [
          "Model calls require `--ai` or the action input `ai: 'true'` and may incur charges. Use them only for workflows and data you can share with the selected providers.",
          {
            list: [
              "Each provider gets the attempt and status. For up to six failures it gets job and step names, category, a primary excerpt and up to five diagnostic lines per failure. Diagnostic lines are capped at 200 characters.",
              "With `--history` or `--remember`, providers also receive related outcome counts and up to three distinct maintainer notes with their observed outcomes.",
              "With `--source` and `contents: read`, the LLM can receive up to nine lines around the first eligible file location in a build, test or lint diagnostic. A log can influence which file is selected. The model may quote the source in its answer.",
            ],
          },
          "CI Doctor reads a regular file of up to 256 KiB at the failed commit. It skips forks, symlinks, hidden paths and vendored code. If no excerpt is available, analysis continues with the logs. Check `analysis.source` for the location or reason.",
          "CI Doctor skips echoed GitHub script groups and masks known keys and common credential patterns. Redaction is best effort. Keep secrets out of logs and notes, and check the report before sharing it.",
        ],
      },
      {
        title: "Set up the watchdog",
        blocks: [
          "The [current source build](/docs/cli#initialize-a-repository) requires a named workflow to watch. If you see “no named workflows to watch”, set a top-level `name` in an existing workflow or add the [starter workflow](/docs#add-the-workflow). The v0.4.0 generator can produce a placeholder, so check the names before committing.",
          "Start with a read-only watchdog. Run this at the target repository root to generate a workflow that investigates failures and timeouts without recording outcomes.",
          { title: "Read-only watchdog", code: "ci-kit init --ci-doctor" },
          "To record outcomes on a separate Git branch, use this command instead. If a watchdog already exists, review and merge the changes manually.",
          { title: "Terminal", code: DOCTOR_WATCHDOG },
          "For optional model review and [90-day cleanup](/docs/ci-doctor#clean-up-old-records), use this command instead. The generated workflow references all four provider secrets and limits model use to runs from this repository. Configure just the secrets you need.",
          { title: "Terminal", code: DOCTOR_AI_WATCHDOG },
          {
            list: [
              "Review `.github/workflows/ci-doctor.yml`. Verify each workflow name and keep the watchdog itself out of the list.",
              "Pin the watchdog action to a trusted revision before granting write access. Recording needs `actions: read` and `contents: write`. Keep code and artifacts from the triggering run out of this privileged workflow.",
              "Commit the file to your default branch. Update the list when you add or rename workflows.",
            ],
          },
          "Omit `--remember` to read existing history without recording new results. The installer leaves existing files alone unless you pass `--force`. Review local edits first. These setup commands leave [automatic recovery](/docs/ci-doctor#authorize-recovery) off.",
        ],
      },
      {
        title: "Repository memory",
        blocks: [
          "The first recorded failure creates a separate `ci-doctor-history` branch. Browse its README or read `history.json` for up to 100 failed steps, with links to original attempts and any fix PRs. The branch omits raw logs, model explanations and source excerpts.",
          "Here’s how one team’s record grew across five npm outages. Select a run to see what the team knew after each retry.",
          { example: "ci-doctor" },
          "A retry counts once CI Doctor observes a later attempt of the same run and commit. Matrix failures count once per attempt. A retry request or draft PR stays unresolved until a follow-up is observed. The watchdog does not backfill or poll.",
          "A later successful run on a different commit for the same branch, workflow and event adds a Compare commits link. Inspect the diff before attributing recovery to a particular change.",
          "Recording starts when enabled. To browse history or find related failures for a run, use a token with `contents: read` and `actions: read`. Replace `OWNER/REPO` and the run ID with your own.",
          {
            title: "Terminal",
            code: `ci-kit ci-doctor --repo OWNER/REPO --history --json
ci-kit ci-doctor --repo OWNER/REPO --run 123 --history --json`,
          },
          "CI Doctor matches the workflow, job, step, failure category and any recognized identifier. The summary shows up to four entries. JSON returns all matches in `memory.incidents` and counts attempts in `memory.outcomes`.",
          "At least two failed retries and no passing retries among related attempts trigger manual review. History alone can never authorize recovery. To see matches inline, grant `contents: read` and add `with: { memory: read }` to the step.",
          "With `contents: write`, record a completed run and leave a maintainer note. On a successful follow-up, the note updates the earlier failures. Keep it to one line of up to 200 characters. Repository readers can see notes in Git, so leave out secrets.",
          {
            title: "Terminal",
            code: `ci-kit ci-doctor --repo OWNER/REPO --run 124 --remember --json \\
  --note 'Regenerated the lockfile with the Node version used in CI.'`,
          },
        ],
      },
      {
        title: "Clean up old records",
        blocks: [
          "Age cleanup is off by default. Preview a 90-day window with `--retention-days`. CI Doctor checks the original failure date and only expires older records with an observed follow-up and no note.",
          { title: "Preview cleanup", code: "ci-kit ci-doctor --repo OWNER/REPO --history --retention-days 90 --json" },
          "Review `memory.expiring` before writing. Unresolved incidents, entries with maintainer notes and unparseable dates survive age cleanup. The separate 100-step limit still applies when recording failures. Older commits remain available in Git.",
          {
            title: "Save cleanup",
            code: "ci-kit ci-doctor --repo OWNER/REPO --history --retention-days 90 --remember --json",
          },
          "Saving requires `contents: write`. Check `memory.pruned` for the count and `memory.recorded` for whether a commit was made. For ongoing cleanup, set `retention-days: 90` alongside `memory: write` in the watchdog.",
        ],
      },
      {
        title: "Read the diagnosis",
        blocks: [
          "Compare [five sample failures](/#ci-doctor) with local rules and AI review. The `decision` field tells you what CI Doctor recommends.",
          {
            headers: ["Decision", "Evidence", "Next step"],
            rows: [
              [
                "`rerun`",
                "All failures look temporary on the first attempt, such as a registry 503.",
                "Retry failed jobs and their dependents once.",
              ],
              [
                "`fix`",
                "A failed assertion, dependency error or formatting problem.",
                "Inspect the flagged line or file and prepare a fix.",
              ],
              [
                "`review`",
                "An ambiguous deployment, a repeated outage or missing evidence.",
                "Check the run and any side effects manually.",
              ],
              ["`none`", "The run passed.", "No action needed."],
            ],
          },
          "Read `action` to see what happened. Its value is `none`, `rerun_requested` or `fix_pr`. A request means GitHub accepted the retry. Check the next attempt for the result.",
          "Give the action step `id: doctor` to read `steps.doctor.outputs.decision`, `steps.doctor.outputs.action` and `steps.doctor.outputs.pr-url` in later steps.",
        ],
      },
      {
        title: "Authorize recovery",
        blocks: [
          "Only enable recovery for trusted workflows that are safe to repeat. Add `apply: 'true'` next to `memory` in the watchdog’s `with` block or pass `--apply` to the CLI after reviewing the diagnosis. ci-doctor checks the run attempt and branch tip before acting on a same-repository push or pull request.",
          {
            headers: ["Recovery", "What to grant"],
            rows: [
              [
                "Retry failed jobs",
                "`actions: write` and `contents: read`. Keep `contents: write` if recording history.",
              ],
              [
                "Open a draft PR",
                "`pull-requests: write` and the repository setting that allows GitHub Actions to create PRs. Automatic Go formatting also needs `contents: write`.",
              ],
            ],
          },
          "Deploy, publish, rollout and release steps can have side effects even after a timeout. Check what went live before considering another attempt.",
          "Automatic edits cover Go formatting only. For a formatting-only failure naming 1–10 eligible Go files, CI Doctor can format the files and open a draft PR. Review the diff and verify CI before merging.",
          "For any other fix, push a tested branch ahead of the failed commit in the same repository, without divergence. Supplying `--fix-branch` disables retries. The draft targets the failed branch.",
          {
            title: "Terminal",
            code: `ci-kit ci-doctor --repo OWNER/REPO --run 123 --json \\
  --fix-branch fix/invoice --apply`,
          },
        ],
      },
      {
        title: "Try it offline",
        blocks: [
          "Pipe in a failed test to see the assertion and a focused test command. A saved log counts as one failed step and stays offline unless you add `--ai`. It cannot change GitHub.",
          {
            title: "Terminal",
            code: DOCTOR_OFFLINE,
          },
          "Expect `decision` to be `fix` and the CLI to exit with `1`. You can also pass a plain text file up to 8 MiB with `--log failed-step.log`. See [CLI exit codes](/docs/cli#handle-exit-codes) for the difference between a diagnosed failure and a command error.",
        ],
      },
    ],
  },
  {
    id: "release",
    title: "Release",
    summary: "Draft release notes from commits and find missing upgrade instructions.",
    tip: "A short PR title can hide a big change. Check why sessions expire sooner and what people need to do next.",
    sections: [
      {
        title: "Resolve a blocker",
        blocks: [
          "In this local example, seven commits produce three entries. Check the authentication change in PR 184 and try the verified instruction to see how the customer notes change.",
          { example: "release" },
          "The title says “simplify authentication middleware”. The evidence at `auth.ts:1` shows that `SESSION_DAYS` fell from 30 to 7. Confirm the new behavior with the team, then add a `Migration:` trailer at the end of the PR description. Preserve it in the merge commit for future range reviews.",
          {
            title: "PR or commit trailer",
            code: "Migration: If your session expires after seven days, sign in again.",
          },
          "For a local preview of an existing commit, replace the sample tag and SHA with your own. Use `--migration` for upgrade instructions or `--edit` for the note itself. Each override needs a unique prefix of at least seven characters and one line of up to 200 characters. Keep credentials and URLs out.",
          {
            title: "Local override",
            code: `ci-kit release --since v1.2.0 --check \\
  --migration '61bceb41=If your session expires after seven days, sign in again.'`,
          },
        ],
      },
      {
        title: "Review a PR or range",
        blocks: [
          `[Install the CLI](/docs/cli#install-locally) from the [verified downloads](${RELEASE}). Use a Git checkout with full history and tags. Running ` +
            "`ci-kit release` locally needs no model key and ignores uncommitted changes.",
          { title: "Local preview", code: "ci-kit release" },
          "For one PR, fetch the base and head commits first. Replace `main` and `184` with your branch and PR number. The CLI reads GitHub metadata and checks the changes locally from the merge base to the PR head. A private repository needs `GH_TOKEN` or `GITHUB_TOKEN`.",
          { title: "Single pull request", code: "git fetch origin main refs/pull/184/head\nci-kit release --pr 184" },
          "Use `--repo OWNER/REPO` to specify the GitHub repository. Only `--pr` reads the PR description. Run it separately from `--since`, `--head` and `--draft`.",
          { title: "Markdown review", code: "ci-kit release --since v1.2.0 --head main --tag v1.3.0 --report" },
          "The range starts after `--since` and includes `--head`, which defaults to `HEAD`. Git follows the first parent and counts a merge once. Without a base, the nearest version tag wins, including prereleases or a tag at the head. For a tagged release, specify the previous tag. Without any version tag, the range includes the initial commit.",
          "Use `--report` to see sources, exclusions and a Markdown preview. Add `--summary` in Actions to append the review to `GITHUB_STEP_SUMMARY`.",
        ],
      },
      {
        title: "Choose the audience",
        blocks: [
          { title: "Customer notes", code: "ci-kit release --since v1.2.0 --audience customers --markdown" },
          "With `--markdown` you get just the notes, including a draft warning when blocked. Check the wording for internal names and confirm deployment before sharing.",
          {
            headers: ["Audience", "What readers see"],
            rows: [
              ["`developers`", "The default includes sources, docs and rollout caveats. It skips routine internal work."],
              ["`customers`", "Hides PR and commit references, routine docs, internal work and flagged features. Breaking changes and deprecations stay visible."],
              ["`internal`", "Also includes maintenance, tests and CI work."],
            ],
          },
          "Put trailers together at the end of the message. Use `Release-Note:` to supply wording or surface internal work. Use `Deprecation:` for a retirement.",
          {
            list: [
              "`Release-Group: csv` combines the two export changes in one section. Each source stays attached to the entry.",
              "`Feature-Flag: csv-export` signals a limited rollout. Check availability separately. A flag cannot prove deployment.",
              "A Git revert cancels its in-range target only when paths, file modes and blob IDs match in reverse. A partial revert stays visible. Reverting an exact revert restores the original change.",
            ],
          },
          "Local rules can spot breaking trailers, removed CLI options and some changed numeric defaults. They can miss indirect changes. Inspect the source and any truncation warnings. Truncated comparisons block drafts.",
        ],
      },
      {
        title: "Preview in GitHub Actions",
        blocks: [
          "The [one-file workflow](/#start/release) already includes this preview. Use the standalone example only for a dedicated release workflow. The action reads the PR number from the event and appends a review to the job summary. This workflow uses the job token with read-only access. It posts no comment and needs no model keys.",
          { title: ".github/workflows/release.yml", code: releaseWorkflow() },
          'Set `check: "true"` to fail on blockers or no selected entries, including internal-only changes excluded for this audience. Check that `steps.release.outputs.ready` equals `true` before using `notes`. Treat outputs as untrusted data.',
          `[Configure the action](/#start/release) · [CLI guide](${SOURCE}/docs/release.md) · [Release action](${REPO}/tree/${ACTION_REF}/actions/release) · [Action inputs](${SOURCE}/actions/release/action.yml)`,
        ],
      },
      {
        title: "Authorize writes",
        blocks: [
          "Enable each write separately. The CLI needs `GITHUB_TOKEN` or `GH_TOKEN` and an explicit repository via `--repo OWNER/REPO` or `GITHUB_REPOSITORY`. Keep untrusted forks read-only and free of secrets. A blocked draft can still leave label or memory updates, so check each result.",
          {
            headers: ["Opt-in flag", "Permission and effect"],
            rows: [
              ["`--labels`", "Grant `pull-requests: write` with `--pr` to synchronize reserved release labels only."],
              ["`--remember`", "Grant `contents: write` to record a snapshot and explicit corrections on `ci-kit-releases`."],
              ["`--draft --tag v1.3.0`", "Grant `contents: write` to prepare a GitHub draft for a pushed head with entries and no blockers."],
            ],
          },
          "The command never publishes a release or pushes a tag. It can refresh only a matching, unedited ci-kit draft on the same commit or a descendant. Manual edits, uncertain ownership, a published release or a conflicting tag stop the update. Serialize writes by tag and review the draft manually.",
          "Use `--history` with `contents: read` to reuse corrections. Each belongs to one audience and change. PR edits are tied to the PR, base and head. After a merge or squash, the PR number, paths, modes and before/after object IDs must match. Review a changed patch again.",
          "The branch keeps 30 recent snapshots, up to eight deprecations per snapshot and 100 corrections in `releases.json`. Repository readers can also see older records in Git history. In Actions, `memory` defaults to `off` and accepts `read` or `write`.",
        ],
      },
      {
        title: "Optional AI and privacy",
        blocks: [
          "Only `--ai` permits model calls. Use it on trusted changes when sharing is authorized. Automatic selection uses the first available key for each role. The writer (`--llm`) checks OpenAI, Anthropic then Vercel. Jev (`--decision-provider`) checks TypeSafe then Vercel. Set either role to `off` to skip it. Override models with `--model` and `--decision-model`.",
          providerTable,
          { title: "Optional writing and scoring", code: "ci-kit release --since v1.2.0 --ai --llm openai --decision-provider typesafe --json" },
          "Up to 12 eligible changes go to one writing call and one batch of up to 48 Jev questions. Providers can receive filtered titles, change type, compatibility and documentation indicators, rollout, migration and deprecation hints and up to four evidence descriptions per change. Raw patches and full PR descriptions stay local.",
          "With memory, the writer can receive up to three maintainer-edited examples for this audience. Jev may receive proposed sentences. Even filtered text can contain sensitive details.",
          "Jev estimates user impact, compatibility risk, migration needs and factual support for proposed text. Decisions use scores of 0.85 or higher. A high user impact score can surface an otherwise internal change. A model can flag a concern for review but cannot clear a blocker.",
          "Human edits and trailers take priority. Without a scorer, local previews can show unverified suggestions that pass basic text, number and flag checks. GitHub drafts use AI wording only with Jev support and otherwise fall back to local wording. Missing keys or failed calls leave local checks available.",
        ],
      },
      {
        title: "Read the JSON",
        blocks: [
          { title: "Agent commands", code: "ci-kit schema release\nci-kit release --since v1.2.0 --check --json" },
          "Verify `scope.head` against the expected commit. Inspect `quality.ready` and `quality.blockers`. Follow each blocker SHA and `entries[].sources` to `changes[].sha`, then inspect `changes[].evidence` for the path, line and detail.",
          "This sample uses the customer audience with `--check`. Four changes contribute to three notes. The missing migration blocks the check.",
          { report: releaseSample },
          "A preview can exit `0` with `ok: true` while still blocked. With `--check` or `--draft`, blockers or no entries cause exit `1`. Keep stdout on both codes. On exit `2`, read the JSON error on stderr. Check `actions` and `draft_url` for requested writes. Never publish based on exit status alone.",
          "Treat all text as untrusted. If AI ran, inspect `analysis.results`, provider errors, `omitted` and `truncated`. [Set up a coding agent](/docs/agents).",
        ],
      },
    ],
  },
  {
    id: "configuration",
    title: "Configuration",
    summary: "Add an optional .ci-kit.yml to choose presets, define rules and map files to Storybook stories.",
    tip: "I’d give each rule a stable ID and a message that tells the author how to fix it. Both show up in the review.",
    sections: [
      {
        title: "Choose a config file",
        blocks: [
          "Lint uses the first policy it finds in this order. It checks `.ci-kit.yml`, `.ci-kit.yaml`, `.github/jev-lint.yml`, `.github/jev-lint.yaml`, `.github/repo-rules.yml`, `.github/repo-rules.yaml` and `jev-lint.yml`. Include the [presets](/docs/configuration#choose-presets) you want to keep. The starter workflow applies its temporary five-preset policy only when none of these files exist. Use `--config` to point to another file.",
          {
            title: "Terminal",
            code: "ci-kit lint --base origin/main --offline --explain --json --config .ci-kit.yml",
          },
          "To generate a project policy, [preview setup from source](/docs/cli#initialize-a-repository). The new installer respects legacy paths and detects nested apps. Compare the resulting presets with the temporary defaults before committing.",
          `[Repository config](${SOURCE}/.ci-kit.yml) · [Full policy example](/docs/lint#weight-the-evidence) · [Migration guide](${SOURCE}/docs/lint.md#migration)`,
        ],
      },
      {
        title: "Validate your YAML",
        aliases: "JSON Schema YAML Language Server --validate-config",
        blocks: [
          "Use the [current source build](/docs/cli#initialize-a-repository) locally and in CI. Older binaries including v0.4.0 can ignore new policy keys. Check the workflow version before sharing model input.",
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
  ts-no-debugger:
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
              ["`typescript`", "JavaScript and TypeScript imports, debugger statements and file length"],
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
    summary: "Install ci-kit, preview repository setup and run checks on a committed diff.",
    tip: "I review the current checkout. Commit your edits first and fetch the latest base branch so I can compare the right changes.",
    sections: [
      {
        title: "Initialize a repository",
        aliases: "ci-kit init --dry-run setup preview --offline --ai",
        blocks: [
          "Use `ci-kit init` to generate PR checks and a policy for your project. Both [one-file workflows](/docs#add-the-workflow) work with the [v0.4.0 download](/docs/cli#install-locally). To generate the combined workflow, preview changes, switch modes or use expanded lint provider discovery, build the [current source](https://github.com/liorheber/ci-kit) with Go 1.22.2 or later.",
          { title: "In the ci-kit source checkout", code: sourceInstall },
          "Put the installed binary on your PATH. Return to the repository you want to set up. Check that `ci-kit schema init` lists `--dry-run`, then preview without writing files.",
          { title: "In the target repository", code: "ci-kit schema init\nci-kit init --dry-run --json" },
          "Check `detected` and `presets` against the project. Each `files[].action` is `create`, `keep` or `replace`. The `preview` shows the proposed template, even for files marked `keep`. Inspect existing files locally. Read `suggestions[]` for optional checks. [See a setup example](/#start/cli).",
          { title: "Apply in the target repository", code: "ci-kit init" },
          "Plain init preserves existing AI settings. The source build keeps modified workflows and legacy policies. Check existing CI scripts for duplicate jobs and merge missing checks by hand. Review the diff before committing. Beware that `--force` can overwrite your work, including a customized policy.",
          "For an unchanged starter workflow, choose one mode below. First review [provider data and charges](/docs#how-providers-are-chosen). Adding `--dry-run --json` previews the switch. With `--ai`, `local_providers` reflects your local shell only. GitHub resolves its own secrets on each run.",
          { title: "Opt in on trusted PRs · source build", code: "ci-kit init --ai" },
          { title: "Turn model calls off · source build", code: "ci-kit init --offline" },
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
          "These downloads install the release. For the new setup options, follow the [source build instructions](/docs/cli#initialize-a-repository). [Tagged actions](/docs#add-the-workflow) install their own verified executable without Go.",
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
          "For ci-doctor, a history listing or successful run exits `0`. A failure log or any other run state exits `1`, even after a retry request or draft PR. Input and runtime errors exit `2`. In GitHub Actions, a completed diagnosis passes the ci-doctor step and preserves the original job failure.",
          "If a branch comparison exits `2`, a shallow checkout may lack the base commit. Fetch the missing branch or use `fetch-depth: 0` in the checkout step.",
        ],
      },
    ],
  },
  {
    id: "agents",
    title: "Coding agents",
    summary: "Ask your agent to review a pull request, investigate a failure or set up ci-kit.",
    tip: "Keep stdout on exit 0 or 1. If a check exits 2, read the error on stderr.",
    sections: [
      {
        title: "Copy a prompt",
        aliases: "agent review prompt",
        blocks: [
          "[Install ci-kit](/docs/cli#install-locally) where your agent runs. For a failed run, include the GitHub Actions URL and grant Actions read access.",
          { title: "PR Brief + Lint", code: reviewPrompt, disclosure: "Review a pull request" },
          { title: "CI Doctor", code: toolPrompts["ci-doctor"], disclosure: "Diagnose a failed run" },
          { title: "Visual Diff", code: toolPrompts["visual-diff"], disclosure: "Compare two screenshots" },
          { title: "Lint", code: toolPrompts.lint, disclosure: "Check repo rules" },
          { title: "PR Brief", code: toolPrompts["pr-brief"], disclosure: "Trace a risky change" },
          { title: "Release", code: toolPrompts.release, disclosure: "Check release readiness" },
          "Give your agent the [Markdown guide](https://ci-kit.com/docs/agents.md) or [docs index](https://ci-kit.com/llms.txt).",
        ],
      },
      {
        title: "Copy a setup prompt",
        aliases: "agent setup prompt",
        blocks: [
          `Open the target repository in your agent. This prompt follows [AGENTS.md](${agentGuide}) and the [ci-kit skill](${agentSkill}). The [setup preview](/docs/cli#initialize-a-repository) requires a source build. Without it, the agent can inspect CI manually and use the standalone workflow.`,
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
          "In a [Release report](/docs/release#read-the-json), `ok` follows the exit status. Inspect `quality.ready` and `quality.blockers` separately before proposing a draft.",
          "A runtime error with `--json` includes `ok`, `command` and `error` on stderr. A failed rule returns the usual `findings` array on stdout. See the [exit code reference](/docs/cli) for details.",
        ],
      },
    ],
  },
];

export const route = (doc: Doc) => (doc.id === "start" ? "/docs" : "/docs/" + doc.id);
export const slug = (heading: string) => heading.toLowerCase().replace(/[^a-z0-9]+/g, "-");

const catalog = docs.flatMap((doc) =>
  doc.sections.map((section) => {
    const terms = [doc.title, "ci-kit " + doc.id, section.title, section.aliases].join(" ").toLowerCase();
    return {
      doc,
      title: section.title,
      href: route(doc) + "#" + slug(section.title),
      terms,
      keywords: terms + " " + JSON.stringify(section.blocks).toLowerCase(),
    };
  }),
);

export function matchWords(query: string) {
  const words = query
    .toLowerCase()
    .replace(/[?.,!]/g, " ")
    .trim()
    .split(/\s+/);
  return (text: string) => words.every((word) => text.includes(word));
}

export function searchDocs(query: string) {
  const matches = matchWords(query);
  return query.trim()
    ? catalog
        .filter((item) => matches(item.keywords))
        .sort((a, b) => Number(matches(b.terms)) - Number(matches(a.terms)))
    : [];
}
