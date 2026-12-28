# Test Check

Run the tests a pull request adds or edits on the code from before the change. They should fail there, then pass every time on the new code. See the [full guide](../../docs/test-check.md).

This job **runs project code**, like your normal tests. Keep it read-only and give it no secrets. It makes no model calls and needs no GitHub token.

## Pull requests

[Configure the workflow](https://www.ci-kit.com/#start/test-check) or save this example as `.github/workflows/test-check.yml`. Install your toolchain and packages the same way your test job does. This one is for Node.js.

```yaml
name: Check new tests
on: pull_request
permissions:
  contents: read
jobs:
  test-check:
    runs-on: ubuntu-latest
    timeout-minutes: 20
    steps:
      - uses: actions/checkout@11d5960a326750d5838078e36cf38b85af677262
        with:
          ref: ${{ github.event.pull_request.head.sha }}
          fetch-depth: 0
          persist-credentials: false
      - uses: actions/setup-node@49933ea5288caeca8642d1e84afbd3f7d6820020
        with:
          node-version: 24
      - run: npm ci
      - uses: liorheber/ci-kit/actions/test-check@v0.6.0
```

Keep `fetch-depth: 0`. The check needs the commit where the change branched off. For Go, replace the Node.js steps with `actions/setup-go`. For Python, create the environment and install your packages before the last step.

The action uses the `v0.6.0` tag to download the matching binary and verify its checksum. To pin the action to a commit instead, set `version: v0.6.0` as well.

## Inputs

| Input | Default | Purpose |
| --- | --- | --- |
| `base` | PR base SHA | Compare with the commit where the change branched from this ref. |
| `head` | PR head SHA, otherwise `HEAD` | The commit to check. |
| `strict` | `false` | Fail on tests that passed before, flaky tests, failures and tests that did not run. |
| `repeat` | `3`, or `test_check.repeat` | Runs on the new code, from 1 to 20. |
| `timeout` | `10m` | Time limit for all runs together. |
| `working-directory` | `.` | Check only the tests below this directory. |
| `setup` | Empty | Shell command that prepares each copy, such as `npm ci && npm run build`. |
| `command`, `tests` | Empty | [Use another test runner](../../docs/test-check.md#use-another-test-runner). Put one glob per line in `tests`. |
| `config` | Repository policy | Path to a YAML file with a `test_check` section. |
| `report-dir` | Empty | Save a Markdown report and light and dark SVGs locally. |
| `version` | Action ref | A release tag from v0.6.0, or `source` to build the checked-out action with Go. |

## Results

The job summary shows each test on both sides. Findings also appear as warnings on the changed lines. Check `steps.<id>.outputs.status` for `confirmed`, `review`, `inconclusive`, `no_tests` or `error`. Counts are available as `tests`, `fails-before`, `passes-before`, `accepted`, `flaky`, `fails-after`, `not-comparable`, `skipped` and `not-run`.

Findings do not fail the step unless `strict` is on. An `error` status always fails it, because no selected test ran on the new code. The action never posts a comment or uploads files.

Start without `strict`. Read a few pull requests first and check how many tests land in `not-comparable`.
