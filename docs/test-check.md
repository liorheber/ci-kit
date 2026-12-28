# ci-kit test-check

A test that was never red on the old code hasn't shown that your change works. Test Check runs your new and edited tests on the old code. They should fail there. Then it repeats them on the new code, where they should pass every time.

[Interactive example](https://www.ci-kit.com/examples/test-check) · [GitHub Action](../actions/test-check/README.md) · [Agent contract](#agent-contract)

## Start with a preview

Install [ci-kit v0.6.0 or later](../README.md#install) and commit your change. Run from the project root.

```sh
ci-kit test-check --dry-run
ci-kit test-check --base origin/main
```

The preview lists the selected tests and commands. It runs no project code. The full check runs tests from both commits, so only use it on code you would run in CI. It needs no configuration, model key or network access of its own.

Both commits go into temporary folders. Your checkout, index, branches and worktrees stay as they are.

## Read a result

Suppose a change gives $2 off orders of $20 or more and adds two tests.

```text
Test check · 1 test already passed before this change

Passed before
  keeps small orders
    src/price.test.ts:9 · added
    Already passes on the old code, so it does not show that this change works.

Fails before, passes now
  discounts large orders
    src/price.test.ts:5 · added
    AssertionError: expected 20 to be 18
```

| Verdict | What it means | What to do |
| --- | --- | --- |
| `fails_before` | It failed on the old code and passed every run on the new code. | Read the old failure once. It should be about the behavior you changed. |
| `passes_before` | It already passed on the old code. | Make it assert what changed, or [say why it is there](#keep-a-test-that-passes-on-both). |
| `flaky` | It passed and failed on the same new code. | Look for shared state, time, order or network use. |
| `fails_after` | It failed every run on the new code. | Check whether it needs a service, a build step or a secret. |
| `not_comparable` | The old code cannot run it, often because it uses something you just added. | Nothing to fix. This is **not** proof that the test works. Read `reason`. |
| `not_run` | The runner gave no result on the new code. | Read `reason`. A missing install or build step is common. |
| `skipped` | The test skips itself, or this machine leaves its file out of the build. | Check the condition. |
| `accepted` | It passed before and a comment in the test says why. | Review the reason with the diff. |

A failure counts only when the changed code is the likely cause. These never count:

- An import or build error, or a test that uses a name the old code doesn't export.
- A failure that doesn't happen again when the old code runs a second time.
- A test that names a data file the change also edited, such as `cases/orders.json`. Copy the file with `--support` if it only serves tests.
- Any failure in a change that only touches tests, docs and CI settings.

In ten commits from ci-kit's own history, 161 changed tests ran on the new code. The check proved 40, found 3 that already passed and couldn't compare 118. Most of those 118 test functions, files or commands that the same commit added. Expect the most from bug fixes and the least from brand-new code.

## Keep a test that passes on both

A test can be useful and still pass on the old code. It may guard existing behavior during a refactor. Say so in a comment inside the test or right above it.

```ts
// test-check: allow Small orders must keep their price.
test('keeps small orders', () => {
  expect(price(5)).toBe(5)
})
```

The reason is required and shows up in the report. Use `#` in Python. The comment never hides a flaky or failing test.

## What it runs

| Tests | Picked up from | Needs |
| --- | --- | --- |
| Go | `*_test.go`, including `Fuzz`, `Example` and testify suite methods | `go` on `PATH` |
| Vitest, Jest | `*.test.*`, `*.spec.*` and `__tests__`, in a package that lists the runner | Installed packages |
| `node:test` | The same names plus `test/` and `tests/`, for files that import `node:test` | Node.js 20 or later |
| pytest | `test_*.py`, `*_test.py` and `tests.py` | pytest in `.venv`, `venv`, the active environment or `python3` |

A test is selected when its own lines change, or when you edit a list of cases in the same file that it reads. Comments, formatting and tests that only moved between files are left out. A table test gets one verdict: `fails_before` means at least one of its cases failed on the old code. Changed fixtures, snapshots, mocks and helpers in test folders go onto the old code along with the tests. Go helpers count when they are `_test.go` files, import `testing`, sit in a folder such as `testdata` or `testutil`, or are `internal` packages that only tests import. Changed pytest and Vitest settings are copied too. Files named for tests, such as `test-utils.ts` or `mock_store.go`, count as helpers unless product code imports them. Code in a folder named `spec` stays behind, because it can be product code. `support_files[]` lists what was copied. Add more with `support` globs. A helper change on its own selects nothing.

A fix often comes with something new, and tests for both sit in one file. A test of the new function can't run on the old code. In Go, the check removes only the tests and helpers that don't build. In Python and JavaScript, a new name becomes a stand-in that raises an error when a test uses it. Either way, the regression test beside it still counts.

Vitest and Jest keep the variables, Node flags and `--config` from your `test` script. Filters and coverage options are dropped. Each side has its own temporary folder, and variables that point into the checkout, such as `GITHUB_WORKSPACE`, point at the copy.

Installed `node_modules` are borrowed from your checkout. Workspace packages point at the matching commit instead, so the old side really is old. For Python, the check stops trusting a result if the old run loads a module from your checkout or from an installed copy of it. With pnpm, a pass on the old side is not used if an installed package links back to code you changed. Set `setup` to install packages in each copy.

### Prepare each copy

Generated code and build output are not in Git, so tests that need them won't run in a clean copy. Use `setup` to create them. It runs in both copies and replaces the borrowed `node_modules`.

```sh
ci-kit test-check --setup 'npm ci && npm run build' --base origin/main
```

### Use another test runner

Give a command, the files it covers and where to write a JUnit report. The check runs it once per test file and gives one verdict per file.

```yaml
test_check:
  command: bundle exec rspec {files} --format RspecJunitFormatter --out {report}
  tests: ["spec/**/*_spec.rb"]
  support: ["spec/factories/**"]
```

Without `{report}`, an exit code is all there is. It can still show that a test already passed, but a failure on the old code is reported as `not_comparable`.

## Configure

All settings are optional and live in `.ci-kit.yml`.

```yaml
test_check:
  strict: true
  repeat: 5
  setup: npm ci
```

| Setting | Flag | Default |
| --- | --- | --- |
| `strict` | `--strict` | `false`. Exit 1 on `passes_before`, `flaky`, `fails_after`, `not_run` and unsupported test files. |
| `repeat` | `--repeat` | `3` runs on the new code, up to 20 |
| `setup` | `--setup` | Empty |
| `command`, `tests` | `--command`, `--tests` | Empty |
| `support` | `--support` | Common test folders and config files |

Validate with `ci-kit lint --validate-config --json`. `--timeout` limits all runs together and defaults to 10 minutes. Set it higher for slow suites.

`not_comparable` never fails a strict check. A feature with new functions would otherwise always fail.

## Run it safely

This command executes tests and any `setup` or `command` from the policy. Treat it like the rest of your test job.

- Use a read-only job with no secrets. Never run it from `pull_request_target`.
- ci-kit removes model keys, GitHub tokens and the runner's command files from the test environment. Other variables pass through.
- Tests can still reach the network and your home folder. The temporary copies are not a sandbox.

## Limits

- It cannot flag changed code that has no test. Use [PR Brief](pr-brief.md) for possible test gaps.
- A failure on the old code can still be the wrong failure. Read the message.
- Three clean runs make a flaky test less likely. They don't rule it out.
- Old code runs with the packages installed now. If the change also updates dependencies, the report says so. Use `setup` to install each side's own versions.
- Uncommitted changes are not included. The report warns about uncommitted test files.
- Partial clones are refused, because files can be missing from the old code. Use a full clone without `--filter`.
- With npm or Yarn, an installed package that imports one of your workspace packages can still load it from your checkout. Use `setup` there.
- Submodules are not fetched into the copies. Git LFS files stay pointers.
- A title built at run time, such as `test(row.name, ...)`, is matched by its place in the file. When two tests could own a result and disagree, both are `not_comparable`.
- Both sides share your home folder. A cache there can carry results from one side to the other.
- On old code that hangs, a run stops after 30 seconds plus four times the new code's time. Tests that were still running are `not_comparable`.
- An old-code error such as `Cannot read properties of undefined` in the test itself counts as `not_comparable`. The same error thrown inside your code counts as a failure, unless the change renamed a method or argument and the test's own fake already uses the new name.
- A new field on a returned object can't be told apart from a wrong result. Read the old failure. New methods, enum members and constants are recognized.
- A `Mock()` accepts any call, so a test of a renamed call on one counts as proof.
- In Python, passing a new argument at the top level of a test file holds back the whole file.
- If shared Go test setup needs new code, such as `TestMain` or a method on a fake, every test in that package is `not_comparable`.
- A test file that imports a new module only for its side effects can't be compared. Nor can one whose top level needs a real value from a new name, such as `if LIMIT > 3` in Python.
- With `node:test`, using a new name inside `describe` but outside a test can hold back other tests in that file.
- A changed snapshot or golden file selects no test by itself. The report names the file, and `--test` checks one test.
- A product file that sits in `fixtures` or `testing` and is only imported by tests looks like a helper. Its new version goes onto the old code.
- On macOS, a system program that a test starts in the background can outlive the run.
- Playwright, Bun, Mocha and other runners need `command`.

## Agent contract

Read `ci-kit schema test-check` before parsing. Preview first, and get permission before running project code you don't trust.

```sh
ci-kit test-check --dry-run --json --base origin/main
ci-kit test-check --json --base origin/main
```

| Field | How to interpret it |
| --- | --- |
| `status` | `confirmed` means every selected test failed before and passes now, or carries a reason. `review` has a finding. `inconclusive` has no finding but some tests could not be compared. `error` means nothing ran on the new code. |
| `tests[]` | Read `verdict`, `reason`, `before.message` and `after.message`. Use `path` and `line` to open the test. |
| `tests[].replay` | Repeats one test on the same two commits. Run it after a fix with `--head HEAD`. |
| `skipped_files[]` | Changed test files nobody checked. |
| `runs[]` | The command, directory, time and problem for each run. |
| `notes[]` | Limits that affect how far to trust this run. |

Fix a `passes_before` test by asserting the changed behavior. Don't weaken the code or add an `allow` comment just to clear the report. Never describe `not_comparable` as a passing check.

Exit 0 means the check finished, including with advisory findings. Exit 1 means a finding under `--strict`. Exit 2 means invalid input, a failed setup or an `error` status. An `error` report still goes to stdout. Other exit 2 errors go to stderr as JSON.

Use `--markdown` for a readable review, `--summary` for GitHub Actions or [`--report-dir`](reports.md) for local Markdown and SVG previews.
