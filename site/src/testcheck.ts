import type { Doc } from "./docs";
import { REPO } from "./data";
import { sourceInstall } from "./onboarding";
import template from "./templates/test-check.yml?raw";
import { firstRun } from "./workflows";

const node = `      - uses: actions/setup-node@49933ea5288caeca8642d1e84afbd3f7d6820020
        with:
          node-version: 24
      - run: npm ci
`;

export const stacks = {
  node: {
    label: "JavaScript or TypeScript",
    hint: "Runs Vitest, Jest and node:test files. Replace npm ci in the YAML if you use another package manager.",
    steps: node,
  },
  go: {
    label: "Go",
    hint: "Runs tests with go test. The Go version comes from go.mod.",
    steps: `      - uses: actions/setup-go@40f1582b2485089dde7abd97c1529aa768e1baff
        with:
          go-version-file: go.mod
`,
  },
  python: {
    label: "Python",
    hint: "Runs pytest from .venv. Replace requirements.txt with the way your project installs packages.",
    steps: `      - uses: actions/setup-python@a26af69be951a213d495a4c3e4e4022e16d87065
        with:
          python-version: "3.13"
      - run: python -m venv .venv && .venv/bin/pip install pytest -r requirements.txt
`,
  },
};
export type Stack = keyof typeof stacks;

export function testCheckWorkflow(stack: Stack = "node", strict = false) {
  return template.replace(node, stacks[stack].steps) + (strict ? '        with:\n          strict: "true"\n' : "");
}

export const testCheckCommands = {
  preview: {
    code: firstRun["test-check"],
    hint: "Lists the added and edited tests. Runs no project code.",
  },
  run: {
    code: "ci-kit test-check --base origin/main",
    hint: "Runs the tests on both commits. Commit your change first and replace origin/main with your PR base.",
  },
  strict: {
    code: "ci-kit test-check --base origin/main --strict",
    hint: "Exits 1 if a test already passed, flakes, fails or doesn’t run.",
  },
};

export const allowExample = `// test-check: allow An empty cart must stay free.
test('empty cart is free', () => {
  expect(price(0)).toBe(0)
})`;

export const testCheckDoc: Doc = {
  id: "test-check",
  title: "Test Check",
  summary: "Test Check runs your new and edited tests on the old code. They should fail there, then pass every time on the new code.",
  tip: "If the old code can’t run a test, the result proves nothing. That’s common when a change adds new functions, so read those tests yourself.",
  sections: [
    {
      title: "Check a branch",
      aliases: "install CLI quickstart preview dry run red green new tests",
      blocks: [
        "Test Check needs ci-kit v0.6.0 or later. [Install the CLI](/docs/cli#install-locally), or build it from a trusted [ci-kit checkout](" + REPO + ") with Go 1.22.2 or later.",
        { title: "ci-kit checkout", code: sourceInstall },
        "Commit your change, then preview it from the project root. The preview lists the selected tests and runs no project code.",
        { title: "Preview", code: testCheckCommands.preview.code },
        { title: "Run the tests on both commits", code: testCheckCommands.run.code },
        "The old code is the commit where your branch left the base. Both commits go into temporary folders, so your checkout, index and branches stay as they are. No model key or GitHub token is needed.",
        "[Choose a local check](/#start/test-check/cli) · [Copy an agent prompt](/#start/test-check/agents) · [Full command reference](" + REPO + "/blob/main/docs/test-check.md)",
      ],
    },
    {
      title: "Try three new tests",
      aliases: "example demo passes before fails before not comparable",
      blocks: [
        "A change takes 10% off every cart and adds three tests. All three pass on the new code. Choose one to see what it did on the old code.",
        { example: "test-check" },
      ],
    },
    {
      title: "Read a result",
      aliases: "verdict fails_before passes_before flaky fails_after not_comparable not_run skipped accepted",
      blocks: [
        {
          headers: ["Verdict", "What it means", "What to do"],
          rows: [
            ["`fails_before`", "Failed on the old code and passed every run on the new code.", "Read the old failure once. It should be about the behavior you changed."],
            ["`passes_before`", "Already passed on the old code.", "Assert what changed or [say why the test is there](/docs/test-check#keep-a-test-that-passes-on-both)."],
            ["`flaky`", "Passed and failed on the same new code.", "Look for shared state, time, order or network use."],
            ["`fails_after`", "Failed every run on the new code.", "Check for a missing service, build step or secret."],
            ["`not_comparable`", "The old code can’t run it.", "Nothing to fix. It isn’t proof that the test works."],
            ["`not_run`", "The runner gave no result on the new code.", "Read the reason. An install or build step is often missing."],
          ],
        },
        "A test that skips itself is reported as `skipped`. One that carries a reason is `accepted`.",
        "An import or build error on the old code never counts as a failing test. If a change adds mostly new functions, expect many tests to be `not_comparable`.",
      ],
    },
    {
      title: "Keep a test that passes on both",
      aliases: "allow comment suppress refactor characterization regression",
      blocks: [
        "A test can guard existing behavior and still be worth adding. Say why in a comment inside it or right above it. The reason shows up in the report.",
        { title: "src/checkout/price.test.ts", code: allowExample },
        "Use `#` in Python. The comment never hides a flaky or failing test.",
      ],
    },
    {
      title: "Choose what runs",
      aliases: "Vitest Jest pytest node:test Go rspec Playwright JUnit setup configuration strict repeat monorepo",
      blocks: [
        "Test Check finds Go, Vitest, Jest, `node:test` and pytest tests. It selects a test only if its own lines changed. Formatting and moved tests are left out. Changed fixtures, snapshots and helpers go onto the old code with the tests.",
        "Generated code isn’t in Git, so tests that need it won’t run in a clean copy. Use `setup` to create it in both copies. In a monorepo, `--cwd` limits the check to one folder.",
        { title: ".ci-kit.yml", code: "test_check:\n  setup: npm ci && npm run build\n  repeat: 5\n  strict: true" },
        "For another runner, give a command, its files and a JUnit report path. You get one verdict per file.",
        { title: "RSpec", code: "test_check:\n  command: bundle exec rspec {files} --format RspecJunitFormatter --out {report}\n  tests: [\"spec/**/*_spec.rb\"]\n  support: [\"spec/factories/**\"]" },
        "New code runs three times by default. Set `repeat` up to 20 to look harder for flaky tests. Playwright and Bun files are listed in `skipped_files` unless you set a command.",
      ],
    },
    {
      title: "Read the JSON",
      aliases: "exit codes status strict replay schema agent",
      blocks: [
        { title: "List tests that need attention", code: `ci-kit test-check --base origin/main --json |
  jq '.tests[] | select(.verdict != "fails_before") | {id, verdict, reason, replay}'` },
        "Run `ci-kit schema test-check` for the full format. Start with `status`. `confirmed` means every selected test failed before and passes now, or carries a reason. `review` has a finding. `inconclusive` has none, but some tests couldn’t be compared. `error` means no test ran on the new code.",
        "Read `before.message` for the old failure and `notes[]` for anything that limits the result. `replay` repeats one test on the same two commits. After a fix, run it with `--head HEAD`.",
        "Findings exit 0 unless you use `--strict`, which exits 1. It never fails on `not_comparable`. Invalid input, a failed setup or an `error` status exits 2.",
      ],
    },
    {
      title: "GitHub Actions",
      aliases: "CI pull request workflow summary annotations strict security secrets",
      blocks: [
        "This job runs project code like your normal tests. Keep it read-only and give it no secrets. Results go to the job summary, with warnings on the changed lines. It never posts a comment.",
        { title: ".github/workflows/test-check.yml", code: testCheckWorkflow() },
        "Install packages the way your test job does. Keep `fetch-depth: 0` so the old commit is there. Read a few pull requests before you turn on `strict`.",
        "ci-kit keeps model keys and GitHub tokens away from the tests. The temporary copies aren’t a sandbox, so never run this from `pull_request_target`.",
        "[Configure the workflow](/#start/test-check) · [Inputs and outputs](" + REPO + "/blob/main/actions/test-check/README.md)",
      ],
    },
  ],
};
