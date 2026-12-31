import { checkout } from "./checkout";
import type { Article } from "./types";

const install = "[Install ci-kit](/docs/cli#install-locally)";
const scratchRepo = {
  title: "Create a disposable Git repository",
  code: `lab=$(mktemp -d) &&
  cd "$lab" &&
  git init -q &&
  git config --local user.name Demo &&
  git config --local user.email demo@example.invalid &&
  pwd`,
};

export const tutorials: Article[] = [
  {
    slug: "diagnose-github-actions",
    title: "How to diagnose a failed GitHub Actions workflow",
    tool: "ci-doctor",
    summary: "Look up common GitHub Actions errors in your browser. Save the first failed step’s log before retrying, then use CI Doctor offline to investigate the full log.",
    sections: [
      {
        title: "Which line explains the failure?",
        blocks: [
          "A final exit code tells you that a command failed. Look just above it for a compiler diagnostic, a test assertion or a network response. Record the commit, attempt number and job name so a teammate can find the same evidence.",
          "If the SHA differs from the commit you pushed or Git says `fatal: bad object`, [check the pull request checkout and its history](/learn/github-actions-checkout-sha) first.",
          "In the [GitHub Actions run log](https://docs.github.com/en/actions/how-tos/monitor-workflows/use-workflow-run-logs), expand the failed job and copy a link to the relevant line. Save just that step as plain text if you want to work offline. Remove private values before sharing excerpts.",
          `${install} and try this one-line compiler error in a shell. CI Doctor treats the input as a single failed step.`,
          {
            title: "Replay a build failure",
            code: `printf '%s\\n' 'main.go:9:2: undefined: formatTotal' |
  ci-kit ci-doctor --log - --json`,
          },
          "The report returns `decision: fix`, `findings[0].category: build` and `action: none`. Exit 1 is expected for a failure log. Inspect the reference at line 9 and check whether the function exists in the files the runner compiled. A second run of the same build is unlikely to supply a missing declaration.",
        ],
      },
      {
        title: "What would change the decision?",
        blocks: [
          "Keep the command fixed and change only the evidence. This time the registry responds with a server error.",
          {
            title: "Replay a package download failure",
            code: `printf '%s\\n' 'npm error code E503' \\
  'npm error 503 Service Unavailable - GET https://registry.npmjs.org/ms' |
  ci-kit ci-doctor --log - --json`,
          },
          "This produces `category: transient` and `decision: rerun`. It still exits 1 and takes no action. Wait for recovery, then check that repeating the job is safe. A step that publishes or deploys may have already changed something.",
          "See [how often failed workflows pass on rerun](/data) in a sample of public pull requests.",
          "Compare the [registry outage](/examples/ci-doctor) with a [deployment timeout](/examples/ci-doctor/deploy). The rollout might be live even though the runner stopped waiting. For intermittent assertions, [test for order dependence](/learn/flaky-tests-and-retries) before assuming a retry fixed the problem.",
        ],
      },
      {
        title: "How do I recover the original attempt?",
        blocks: [
          "For a real run, use a shell with GitHub Actions read access and replace the owner, repository and run ID. This query contacts GitHub and reads the first attempt of the whole run.",
          {
            title: "Read the original run",
            code: "ci-kit ci-doctor --repo OWNER/REPO --run 123 --attempt 1 --json",
          },
          "If you copied the run URL, use it directly. For example, `ci-kit ci-doctor --run https://github.com/OWNER/REPO/actions/runs/123 --attempt 1 --json` selects the same attempt.",
          "Compare all failed jobs before acting. A package download may recover while a separate build error still blocks the commit. To verify a fix, check the original job on the new commit and record which diagnostic disappeared. See [CI Doctor’s decisions](/docs/ci-doctor#read-the-diagnosis) or follow [a real Prove CI failure](/learn/prove-ci-failure).",
        ],
      },
    ],
  },
  checkout,
  {
    slug: "flaky-tests-and-retries",
    title: "Detect flaky tests and decide when to retry CI",
    tool: "ci-doctor",
    summary: "A test that passes on retry may depend on test order. Run it alone, then after a suspected neighbor on the same revision. Change one input at a time.",
    sections: [
      {
        title: "Can you make the failure repeat?",
        blocks: [
          "Suppose a currency test passes locally but sometimes sees euros in CI. Before retrying the entire suite, capture the test order, random seed, runner image and dependency versions. Keep the code fixed while you replay the order.",
          `${install} and use Node.js with a Bash shell in an empty directory. These two checks share a preference object in the same process.`,
          {
            title: "Create an order-dependent test",
            code: `cat > currency.cjs <<'JS'
const assert = require("node:assert/strict")
const prefs = { currency: "USD" }
const tests = {
  euro() { prefs.currency = "EUR" },
  defaults() { assert.equal(prefs.currency, "USD") }
}
for (const name of process.argv.slice(2)) tests[name]()
JS`,
          },
          {
            title: "Run the same checks in opposite orders",
            code: `node currency.cjs defaults euro
node currency.cjs euro defaults > failed.log 2>&1
ci-kit ci-doctor --log failed.log --json`,
          },
          "The first order passes. The second exits 1 because the default check reads `EUR` instead of `USD`. The final command also exits 1. It reports `category: test` and `decision: fix`. The two executions tell you which earlier check leaked state. The failure log alone cannot establish that.",
        ],
      },
      {
        title: "How do I prove the repair?",
        blocks: [
          "Reset the preference before each check. Replace the last line of the script with the loop below, then run both orders again. In a real suite, give each test a fresh fixture so other preferences cannot leak either.",
          {
            title: "Reset the shared preference before each check",
            code: `for (const name of process.argv.slice(2)) {
  prefs.currency = "USD"
  tests[name]()
}`,
          },
          {
            title: "Both orders should exit 0",
            code: "node currency.cjs defaults euro && node currency.cjs euro defaults",
          },
          "Both orders now pass. Keep the previously failing order in the regression check. If timing still matters, vary concurrency separately and record the result of every attempt, including passes.",
        ],
      },
      {
        title: "When is a retry useful?",
        blocks: [
          {
            headers: ["Evidence", "Next step"],
            rows: [
              ["Same assertion fails after the same neighbor", "Isolate the shared state and verify both orders."],
              ["A package registry returned 503", "Wait for recovery and consider one safe retry."],
              ["Two retries failed on the same image pull", "Inspect the runner network and registry before trying again."],
            ],
          },
          "The [GitHub Actions rerun report](/data#history) counts how often a failed run later passes. A passing retry alone cannot distinguish a flaky test from a temporary outage.",
          "With [repository memory](/docs/ci-doctor#repository-memory), CI Doctor asks for review after at least two observed failed retries and no passing retries among related attempts. A saved log has no such history. Explore the [repeated failure example](/examples/ci-doctor/recurring).",
        ],
      },
    ],
  },
  {
    slug: "local-visual-regression-testing",
    title: "Run Storybook visual regression tests locally",
    tool: "visual-diff",
    summary: "Compare two PNGs locally with ci-kit. Use the full diff and a focused crop to separate an intentional price change from a 36-pixel button shift.",
    sections: [
      {
        title: "Start with a known comparison",
        blocks: [
          `${install} and save [before.png](/checkout/before.png) and [after.png](/checkout/after.png) in the same directory. This pair shows a checkout price change and an unexpected layout shift. PNG mode needs no browser or Git checkout.`,
          {
            title: "Compare the two screenshots",
            code: `ci-kit visual-diff --base-png before.png --head-png after.png \\
  --output-dir review --json`,
          },
          "The default gate exits 1. In `results[0]`, 3,990 of 120,400 pixels differ across two regions. The comparison excludes another 12 anti-aliased pixels. The 430 × 280 canvas stayed the same size.",
          {
            headers: ["Artifact", "What to look for"],
            rows: [
              ["[Focused crop](/checkout/pair.focus.png)", "The button moved 36 pixels right. This accounts for 3,875 changed pixels."],
              ["[Full diff](/checkout/pair.diff.png)", "The smaller region accounts for 115 pixels. The total fell from $60 to $54."],
            ],
          },
          "The focus image shows the largest region. Always inspect the full diff before accepting it. In this example the price change is intentional and the button movement needs investigation.",
        ],
      },
      {
        title: "Check what your threshold would hide",
        blocks: [
          "Use the baseline twice as a control. Then try a pixel budget equal to the original count. Keep separate output directories so the first report survives.",
          {
            title: "Two passing checks with different meanings",
            code: `ci-kit visual-diff --base-png before.png --head-png before.png \\
  --output-dir control --json
ci-kit visual-diff --base-png before.png --head-png after.png \\
  --max-diff-pixels 3990 --output-dir budget --json`,
          },
          "The control counts zero changes. The second run also passes because the count equals the limit, even though the button is still misplaced. Fix the spacing and review a fresh capture before adopting the intended price change as a baseline.",
        ],
      },
      {
        title: "Move the check into a pull request",
        blocks: [
          {
            list: [
              "Capture both commits with the same viewport, device scale, fonts and browser. Freeze animations, time and sample data.",
              "Compare a second capture of the unchanged baseline to measure rendering noise. Investigate instability before loosening the gate.",
              "Preserve the two PNGs, JSON and diff artifacts on exit 1. Treat exit 2 as a failed comparison and fix the capture or configuration.",
            ],
          },
          "For a component library, [compare two Storybook builds](/docs/visual-diff#compare-two-builds) and check which stories were selected. Review a new story’s first screenshot manually. If you need several browser engines or shared baselines, [compare ci-kit, Chromatic and Percy](/learn/ci-kit-vs-chromatic-vs-percy).",
        ],
      },
    ],
  },
  {
    slug: "pull-request-rules",
    title: "How to enforce repository rules on pull requests",
    tool: "lint",
    summary: "Use a paired-file rule to require an API contract edit whenever routes change. Test the rule against two commits before making it a required check.",
    sections: [
      {
        title: "What should make the check fail?",
        blocks: [
          "A team repeatedly asks authors to document new API routes. A paired-file rule can catch a missing edit by comparing file paths in the PR. The reviewer still needs to check whether the contract describes the endpoint accurately. If exceptions depend on PR labels or the author’s description, [compare Lint with Danger JS](/learn/ci-kit-vs-danger-js).",
          "Here is the entire policy for two files at the repository root. In your own repository, merge the rule into the existing policy and substitute the real paths.",
          {
            title: ".ci-kit.yml",
            code: `version: 1
pairs:
  - id: update-contract
    when_changed: ["routes.txt"]
    require_changed: ["api.txt"]
    message: Document the changed endpoints in api.txt.`,
          },
        ],
      },
      {
        title: "Can you make it fail and pass on purpose?",
        blocks: [
          `${install} and use Bash with Git. Start a disposable repository and check that the command prints a new temporary directory. Keep this shell open so the later commands can reuse the original base commit.`,
          scratchRepo,
          {
            title: "Create a local API change",
            code: `printf '%s\\n' 'GET /items' > routes.txt
cp routes.txt api.txt
git add routes.txt api.txt
git commit -qm 'Initial API'
base=$(git rev-parse HEAD)

printf '%s\\n' 'POST /items' >> routes.txt
git commit -qam 'Add a write endpoint'`,
          },
          "Save the policy above as `.ci-kit.yml` in this temporary repository. The policy comes from the working tree. The two files under review come from commits.",
          {
            title: "Validate the policy and catch the missing edit",
            code: `ci-kit lint --validate-config --json
ci-kit lint --base "$base" --offline --explain --json`,
          },
          "Validation returns `valid: true`. The second command exits 1. Look for `rule_id: update-contract` and the evidence `Missing companion change · api.txt`. Save the policy unchanged for the next run.",
          {
            title: "Add the contract change and use the same base",
            code: `printf '%s\\n' 'POST /items' >> api.txt
git commit -qam 'Document POST /items'
ci-kit lint --base "$base" --offline --explain --json`,
          },
          {
            headers: ["Report field", "First run", "After the fix"],
            rows: [
              ["`changed_files`", "1", "2"],
              ["`trace[0].status`", "matched", "pass"],
              ["`trace[0].witness`", "Absent", "api.txt"],
              ["Exit code", "1", "0"],
            ],
          },
          "A skipped rule would tell you very little. The witness shows exactly which file satisfied the rule. Even a deletion can count as a companion change, so inspect that file too.",
        ],
      },
      {
        title: "How do I enforce it on GitHub?",
        blocks: [
          "Commit the reviewed policy and add the [pull request workflow](/docs#add-the-workflow) or merge the lint step into your existing job. Fetch both histories and use the actual PR target for the base. The temporary commit ID above belongs only to the exercise.",
          "Open a test PR with just the route change and verify that Lint fails. Add the contract change and check that the job passes. Then make the tested job a [required status check](https://docs.github.com/en/repositories/configuring-branches-and-merges-in-your-repository/managing-protected-branches/about-protected-branches#require-status-checks-before-merging) on the target branch. Review edits to the policy and workflow themselves so a PR cannot quietly narrow coverage.",
        ],
      },
    ],
  },
  {
    slug: "npm-license-review",
    title: "Check npm dependency licenses for commercial use",
    tool: "license",
    summary: "Start with the exact npm versions you ship. Compare their license evidence with your team’s policy, and send unresolved terms for review before you release.",
    sections: [
      {
        title: "Which packages did the scan cover?",
        blocks: [
          `${install} and run the full inventory from the application root. ci-kit reads the working tree, including local edits. It does not install packages or run their scripts.`,
          {
            title: "Inspect the inventory",
            code: "ci-kit license --offline --json",
          },
          "Check `manifests`, `summary.checked` and `gaps` first. ci-kit can read `package-lock.json` v2 and v3. A manifest alone may miss transitive packages. Compare the inventory with your shipped bundle before treating it as complete.",
          "The [npm lockfile reference](https://docs.npmjs.com/cli/v11/configuring-npm/package-lock-json/) explains where license metadata comes from. Look up the matching package version and inspect its actual license and notices. If [package.json points to a file](https://docs.npmjs.com/cli/v11/configuring-npm/package-json/#license), follow that reference in the distributed package.",
        ],
      },
      {
        title: "Why can a green check still need review?",
        blocks: [
          "Try a fictional receipt font. Save this as `package-lock.json` in a new, empty directory outside your project. There is no installed package or existing policy here.",
          {
            title: "package-lock.json",
            code: `{
  "name": "receipts",
  "lockfileVersion": 3,
  "packages": {
    "": {
      "name": "receipts",
      "dependencies": { "demo-font": "1.0.0" }
    },
    "node_modules/demo-font": {
      "version": "1.0.0",
      "license": "LicenseRef-Demo"
    }
  }
}`,
          },
          {
            title: "Compare review and strict modes",
            code: `ci-kit license --offline --json
ci-kit license --offline --strict --json`,
          },
          "Both runs report one checked package and one item in review. The first exits 0. Strict mode exits 1 because the review is unresolved. Neither run has evaluated whether this font can be included in a commercial installer.",
        ],
      },
      {
        title: "What happens after a policy decision?",
        blocks: [
          "Suppose your team has reviewed the fictional terms and decided to exclude this identifier. Save this file beside the sample lockfile.",
          {
            title: ".ci-kit.yml",
            code: `license:
  deny: [LicenseRef-Demo]
  unknown: review`,
          },
          {
            title: "Verify the decision",
            code: `ci-kit lint --validate-config --json
ci-kit license --offline --json`,
          },
          "The scan now exits 1 with `status: blocked` and `summary.blocked: 1`. The reason is the explicit deny list. For a real dependency, follow `path` and `via` back to its parent, then check whether another version or package meets your requirements.",
          "Record the reviewed version, source of the terms, how you distribute it and any notices your team requires. Rerun a full inventory after changing policy. Use a [dependency-only comparison](/docs/license#github-actions) for routine updates. A scan records a policy outcome and cannot grant legal approval.",
        ],
      },
    ],
  },
  {
    slug: "review-ai-generated-code",
    title: "How to review AI-generated code before merging",
    tool: "pr-brief",
    summary: "Test an agent’s claim that a refactor preserves behavior. Trace a changed line to a caller and run the boundary case that exposes a $5 shipping error.",
    sections: [
      {
        title: "What would disprove the proposed refactor?",
        blocks: [
          "An agent says it simplified free shipping without changing behavior. The rule says orders of $50 or more ship free. Orders of $49 and $51 each cost the same as before. The important input is exactly $50.",
          `${install} and use Git, Bash and Node.js. The example uses Node’s built-in assertions. Check that the setup prints a new temporary directory and stay in that shell for the rest of the exercise.`,
          scratchRepo,
          {
            title: "Create the original implementation and a passing test",
            code: `printf '%s\\n' '{"type":"module"}' > package.json
cat > fee.js <<'JS'
export function fee(total) {
  return total >= 50 ? 0 : 5
}
JS
cat > quote.js <<'JS'
import { fee } from "./fee.js"
export const quote = total => total + fee(total)
JS
cat > fee.test.js <<'JS'
import { fee } from "./fee.js"
import assert from "node:assert/strict"
const expect = x => ({ toBe: y => assert.equal(x, y) })
expect(fee(50)).toBe(0)
JS
node fee.test.js
git add package.json fee.js quote.js fee.test.js
git commit -qm 'Free shipping at 50'
base=$(git rev-parse HEAD)`,
          },
        ],
      },
      {
        title: "Which callers and tests should I inspect?",
        blocks: [
          "In the same temporary directory, commit the proposed edit. PR Brief analyzes committed changes and leaves the code unexecuted.",
          {
            title: "Review the proposed comparison",
            code: `cat > fee.js <<'JS'
export function fee(total) {
  return total > 50 ? 0 : 5
}
JS
git commit -qam 'Refactor shipping fees'
ci-kit pr-brief --base "$base" --json`,
          },
          "The brief exits 0. Open `brief.review_plan[0]` and follow the evidence.",
          {
            headers: ["Location", "What to check"],
            rows: [
              ["`fee.js:2`", "The comparison changed from >= to >. What happens at equality?"],
              ["`quote.js:1`", "The importer adds the fee to the customer’s total."],
              ["`fee.test.js:4`", "The unchanged test expects fee(50) to return 0."],
            ],
          },
          "The brief found one test gap. That count includes unchanged tests. Read the assertion before asking the agent to write another test. Our [Go test discovery study](/learn/go-test-discovery) also shows how a changed test can escape a filename match.",
        ],
      },
      {
        title: "Can I demonstrate the customer impact?",
        blocks: [
          "In this trusted sample, run the existing assertion and inspect the quote on both sides of the cutoff. For a real PR, review the scripts and dependencies before running code in an isolated environment.",
          {
            title: "Inspect the totals and run the test",
            code: `node --input-type=module <<'JS'
import { quote } from "./quote.js"
for (const total of [49, 50, 51]) console.log(total, quote(total))
JS
node fee.test.js`,
          },
          "The proposed checkout quotes $54, $55 and $51. At exactly $50 it charges $5 too much. The test fails with `5 !== 0`. Ask for the inclusive comparison to be restored and keep the assertion unchanged.",
          {
            title: "Verify the repair in this disposable repository",
            code: `git show "$base:fee.js" > fee.js
node fee.test.js`,
          },
          "The test passes again. On a real PR, verify the agreed behavior with the product owner, commit the repair and rerun the review against the original target. If PR Brief reports `scan_limited` or misses an indirect caller, follow that path manually. See [how PR Brief traces references](/docs/pr-brief#trace-callers-and-tests) and [how its evidence differs from Copilot review comments](/learn/ci-kit-vs-github-copilot-code-review).",
        ],
      },
    ],
  },
];
