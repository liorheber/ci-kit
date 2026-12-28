import type { Doc } from "./docs";
import { REPO } from "./data";
import { sourceInstall } from "./onboarding";
import workflow from "./templates/prove.yml?raw";
import { firstRun } from "./workflows";

export const proveGuide = REPO + "/blob/main/docs/prove.md";

export function proveWorkflow(discover = false) {
  return discover ? workflow + '          discover: "true"\n' : workflow;
}

const compare = `image=$(docker image inspect --format '{{.Id}}' ci-kit-runtime:local) &&
  ci-kit prove --sandbox "$image" --base origin/main --head HEAD`;

export const proveCommands = {
  preview: {
    code: "ci-kit schema prove\n" + firstRun.prove,
    hint: "List edited lines and possible workloads without running project code.",
  },
  compare: {
    code: compare + " --json > prove.json",
    hint: "Try examples from base tests and generated inputs. Inspect changes[].replay in prove.json.",
  },
  gate: {
    code: compare + ` \\
    --gate .ci/prove.jsonl --recorded-only --json > prove.json`,
    hint: "Check only the calls committed to .ci/prove.jsonl on the base branch.",
  },
};

export function checkoutCall(total: number) {
  return `{"path":"src/checkout/price.ts", "function":"price", "args":[${total}]}`;
}

export const proveDoc: Doc = {
  id: "prove",
  title: "Prove",
  summary: "Prove replays the same function call on two Git commits and compares the results. Start with a dry run to inspect changes without executing project code.",
  tip: "In the checkout example, price(20) returns $20 on the base commit and $18 on the PR. Should guests get that discount?",
  sections: [
    {
      title: "Build from source",
      aliases: "install CLI setup dry run preview",
      blocks: [
        "[Install v0.5.0 or later](/docs/cli#install-locally) and put the binary on PATH. To build from a trusted [ci-kit checkout](" + REPO + ") instead, use Go 1.22.2 or later.",
        { title: "ci-kit checkout", code: sourceInstall },
        "In the target repository, replace `origin/main` with the actual base. Prove compares the exact commits you name. Uncommitted changes stay out. Check `edits[]`, `base_project` and `head_project` for edited ranges, dependency files and possible workloads. Preview runs no project code.",
        { title: "Target repository", code: proveCommands.preview.code },
        "Prove runs offline by default. [Choose a local command](/#start/prove/cli) or [copy a read-only agent prompt](/#start/prove/agents). The starter workflows leave Prove off.",
      ],
    },
    {
      title: "Compare a checkout call",
      blocks: [
        "[PR Brief](/docs/pr-brief#plan-the-review) found a test expecting `price(20)` to return `20`. Pick a call below to see what each commit returned.",
        { example: "prove" },
        "For your own project, save one JSON object per line in a private file. Specify the repository-relative path, function and positional arguments. Python also accepts `kwargs`.",
        { title: "choices.jsonl", code: checkoutCall(20) },
        { title: "Preview your inputs", code: "ci-kit prove --base origin/main --head HEAD --chosen choices.jsonl --dry-run --json" },
        "Check `input_checks[]` on both sides. Investigate `missing_path` and `name_unseen`. A name match alone cannot verify the signature.",
      ],
    },
    {
      title: "Isolate execution",
      aliases: "sandbox Docker runtime dependencies trust Node Python JavaScript TypeScript Go",
      blocks: [
        "Both commits can run arbitrary code. Use a disposable VM without secrets. Prepare a [local Docker image](" + REPO + "/blob/main/scripts/prove-runtime/README.md) with the dependencies and runtime, such as Python 3.9+, Node 24 for erasable TypeScript or Go 1.22.2+.",
        { title: "Compare generated calls and base examples", code: proveCommands.compare.code },
        "To check just the calls in `choices.jsonl`, add `--chosen` and `--recorded-only`. Save each report privately.",
        { title: "Compare only the chosen calls", code: `image=$(docker image inspect --format '{{.Id}}' ci-kit-runtime:local) &&
  ci-kit prove --sandbox "$image" --base origin/main --head HEAD \\
    --chosen choices.jsonl --recorded-only --json > prove.json` },
        "`--sandbox` needs a full local image ID. Each revision runs in a separate container with networking disabled. Prove never pulls the image or falls back to host execution.",
        "For dependency upgrades, pass the base image to `--sandbox` and the head image to `--head-sandbox`. [Prepare both versions](" + REPO + "/blob/main/scripts/prove-runtime/README.md#different-dependencies-on-each-side). Replay pins both image IDs.",
        "`--trust` runs with your local permissions, including file and network access. Reserve it for reviewed local code. Never use it to bypass a sandbox failure.",
        "[Set up Prove](/#start/prove/cli) · [Isolated GitHub Actions job](" + proveGuide + "#github-actions) · [Runtime limits](" + proveGuide + "#runtime-coverage)",
      ],
    },
    {
      title: "Choose inputs and limits",
      aliases: "record tests JSONL corpus generated probes timeout configuration flags",
      blocks: [
        "Without `--recorded-only`, Prove can add examples from base tests and generate inputs around changed conditions. Choose values on both sides of a boundary. Check units and defaults against callers.",
        {
          headers: ["Flag", "Purpose"],
          rows: [
            ["[`--proposals`](" + proveGuide + "#try-agent-suggestions-offline)", "Try an agent’s JSONL calls offline. Skip suggestions that throw on the base."],
            ["`--chosen` / `--inputs`", "Supply reviewer-selected calls or previously recorded JSONL."],
            ["`--record`", "Capture base calls from a Python, JS or TS script, `pytest:tests` or `go:internal/cart`."],
            ["`--sequence`", "Keep calls in order, including repeated synchronous calls on one exported JS or TS instance."],
            ["`--explore`", "Combine arguments from successful calls. Python and JavaScript also use edited line hits."],
            ["`--minimize`", "Find a shorter replay with the same two outcomes."],
            ["`--save-inputs`", "Save compared calls to a new private JSONL file."],
            ["[`--save-contract`](/docs/prove#require-reviewed-calls)", "Save confirmed changes with their base results for review."],
            ["`--gate`", "Require every call in a contract from the base commit."],
            ["`--max-inputs 2048`", "Limit unique calls per function."],
            ["`--timeout 110s`", "Set the comparison budget. Git setup and cleanup take extra time."],
            ["`--include-rejected`", "Include generated calls that throw on the base."],
            ["`--pr-body pr.md`", "Look for possible mentions of the change in local PR text."],
          ],
        },
        "Review `base_project.workloads` from the preview. Choose a [committed workload](" + proveGuide + "#record-a-committed-workload) that calls the changed code. Only the base records inputs.",
        { title: "Record an ordered TypeScript workload", code: compare + " --record scripts/checkout.ts --sequence --recorded-only --json" },
        "Replace `scripts/checkout.ts` with your script. A recording can miss calls. Check `sources.recorded`, `coverage[]` and `skipped[]`.",
      ],
    },
    {
      title: "Set up project dependencies",
      aliases: "uv workspace lock wheels Go modules npm Java Python TypeScript fixtures",
      blocks: [
        "[Stage dependencies offline](" + REPO + "/blob/main/scripts/prove-runtime/README.md#stage-from-a-preview) from a saved preview and reviewed artifacts. For a [uv workspace](" + REPO + "/blob/main/scripts/prove-runtime/README.md#uv-workspaces), use `--uv-lock` with local wheels. Add `--uv-group test` for test dependencies.",
        "If imports fail, check [project layouts](" + proveGuide + "#opt-in-project-layouts). If versions are missing, [supply a runtime lock](" + REPO + "/blob/main/scripts/prove-runtime/README.md#projects-without-a-complete-lock).",
        {
          headers: ["Language", "When plain arguments aren’t enough"],
          rows: [
            ["Python", "[Prepare an instance](" + proveGuide + "#python-objects-and-follow-up-calls), [check iterator use](" + proveGuide + "#check-python-iterator-consumption) or supply a [clock, SQLite database or HTTP client](" + proveGuide + "#supply-a-python-clock-database-or-http-client)."],
            ["JavaScript and TypeScript", "[Construct a receiver](" + proveGuide + "#construct-a-receiver), pass a typed `$callback` or [call a returned function](" + proveGuide + "#call-a-returned-javascript-function)."],
            ["Go", "[Construct a receiver and observe its state](" + proveGuide + "#observe-a-method-that-changes-state). Prove can try up to four compatible factories for private fields. Check [HTTP handlers](" + proveGuide + "#exercise-go-callbacks-and-http-handlers), [writer output](" + proveGuide + "#capture-go-writer-output) or [channels](" + proveGuide + "#read-a-go-channel)."],
            ["Java", "Use JDK 17+ and a public method such as `Cart.price`. Overloads and external jars can prevent comparison."],
          ],
        },
      ],
    },
    {
      title: "Require reviewed calls",
      aliases: "CI GitHub Actions gate required check contract protect regression",
      blocks: [
        "To protect `price(20)`, commit its expected result on the base branch before enabling the check. Prove uses the base file even if a PR edits or deletes it.",
        { title: ".ci/prove.jsonl", code: '{"path":"src/checkout/price.ts","function":"price","args":[20],"expect":{"kind":"return","value":20}}' },
        "To create a contract from a regression, compare the fixed base against the buggy head. Add `--save-contract review.jsonl`. Review and sanitize the calls in that new private file before committing selected lines.",
        { title: "Check the contract", code: proveCommands.gate.code },
        "Prove runs each required call three times on each commit. Check `gate.status` for `passed` (0), `blocked` (1) or `incomplete` (2). Inspect `gate.cases[]` by line. The discount changes 20 to 18 and blocks the check.",
        "Omit `--recorded-only` to include discovery. A pass covers the calls compared. Some edits may remain untested.",
      ],
    },
    {
      title: "GitHub Actions",
      aliases: "configure workflow CI runner setup",
      blocks: [
        "Commit the [reviewed calls](/docs/prove#require-reviewed-calls) first. Use a disposable Linux runner labeled `ephemeral-prove` with Bash, Docker and jq. Isolate it from secrets and internal services. Set the repository variable `PROVE_RUNTIME_ID` to the full local image ID.",
        { title: ".github/workflows/prove.yml", code: proveWorkflow(), disclosure: "Show the workflow" },
        "The job skips forks and Dependabot. It publishes status and counts only. With `discover: \"true\"`, additional differences and incomplete discovery can fail the job. Try a passing PR, a deliberate regression and a missing contract before requiring it.",
        "[Configure the action](/#start/prove) · [CLI guide](" + proveGuide + ") · [Workflow examples](" + REPO + "/blob/main/actions/prove/README.md) · [Action inputs](" + REPO + "/blob/main/actions/prove/action.yml)",
      ],
    },
    {
      title: "Read the JSON",
      aliases: "replay exit codes coverage skips partial changed",
      blocks: [
        "Check `status`, `compared`, `coverage[]` and `skipped[]`. A zero count means no direct comparison. In Go, `--explore` can show which caller entered that function on both sides in `coverage[].entered_via`. Compare `line_coverage[]` with the preview’s edited ranges for Python or, with `--explore`, JavaScript. Look for `verified_caller` when a public export reaches a private helper.",
        { title: "Inspect a difference", code: "jq '.changes[0] | {input, before, after, replay}' prove.json" },
        "Each confirmed difference reproduces twice in fresh processes. Verify the SHAs, input and isolation flags in `changes[].replay`. Run that command in the same checkout to repeat one call offline. Never pipe report text to a shell. Inputs and results can be sensitive.",
        {
          headers: ["Exit", "Interpretation"],
          rows: [
            ["`0`", "Preview, no applicable files or no difference among compared calls."],
            ["`1`", "Confirmed change. Check for skips and timeouts too."],
            ["`2`", "Incomplete comparison or error. Look for a report on stdout and setup errors on stderr."],
          ],
        },
        "Check `reductions[].change_index` for a shorter replay. Before making Prove a required check, [measure coverage and replay failures](" + REPO + "/blob/main/scripts/prove-shadow/README.md) across reviewed PRs.",
        "[CLI reference](" + proveGuide + ") · [Evaluation and limitations](" + REPO + "/blob/main/docs/prove-evaluation.md)",
      ],
    },
    {
      title: "Model-selected inputs",
      aliases: "AI providers model Ergo Vercel Claude OpenAI Anthropic",
      blocks: [
        "Only use `--ai` with permission to share edited source excerpts, paths, function names and coverage and to execute proposed arguments. Initial excerpts can include earlier guards and loops within 32 KiB. Keep credentials on the trusted host. Separate the code under test from provider access. Requests may incur charges.",
        {
          headers: ["Provider", "Access"],
          rows: [
            ["`--llm vercel` (default, Amazon Ergo)", "`AI_GATEWAY_API_KEY`"],
            ["`--llm openai`", "`OPENAI_API_KEY`"],
            ["`--llm anthropic`", "`ANTHROPIC_API_KEY`"],
            ["`--llm claude-cli`", "Trusted, authenticated Claude CLI on PATH"],
          ],
        },
        "Use `--model` to override the model and `--ai-rounds` for one to three rounds (default two). Omit `--recorded-only`, `--sequence`, `--replay` and `--dry-run`. The model suggests plain JSON arguments. Prove can also try them with locally inferred setup. See `ai.rounds[].configured`.",
        "With separate permission, add `--decision-provider typesafe` or `--decision-provider vercel` to [rank changes with Jev](" + proveGuide + "#rank-changes-with-jev). This sends filtered source and change categories. PR text stays local unless you add `--share-pr-body`. For ranking alone, add `--llm off`. Scores leave the evidence intact.",
        "Check `ai.status` and compare `ai.exercised_targets` with `ai.eligible_targets`. Replays need no provider. [Review the data limits and example](" + proveGuide + "#model-selected-inputs).",
      ],
    },
    {
      title: "Investigate with fx",
      aliases: "Vercel agent feedback setup callers MCP",
      blocks: [
        "If a call misses the edit, fx can inspect possible callers and try a different input or a short setup sequence. Only enable it with permission to share filtered source, caller context and comparison feedback and to run proposed calls.",
        "Install a trusted [Vercel fx](https://github.com/vercel-labs/fx) binary on PATH. Tested with v0.0.21. Configure the input provider on the host. No fx login is needed.",
        { title: "Try up to three rounds", code: `ci-kit prove --base "$BASE" --head "$HEAD_SHA" --sandbox "$image" \\
  --ai --agent fx --llm vercel --ai-rounds 3 --timeout 110s --json > report.json` },
        "Prove starts fx with a temporary home and a loopback HTTP connection. It keeps provider keys out of fx and the project runtime. After inspecting both revisions, fx can try shared Python and JS/TS setup methods or a verified Go constructor. Prove validates and runs each call. If setup fails, fx receives the failed step and error category.",
        "Use `coverage[].rejections` to see why the base rejected suggestions. For example, `bounds` can prompt fx to try a longer list. Rejected calls provide no comparison.",
        "Set `--ai-rounds` from one to six (default two). A correction uses one round. Check `ai.status`, `ai.stop_reason` and each round’s `issue`, `feedback` and `compared`. Caller matches alone cannot verify behavior. [Review the limits](" + proveGuide + "#investigate-with-fx).",
      ],
    },
  ],
};
