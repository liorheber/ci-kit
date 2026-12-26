# ci-doctor

Paste a GitHub Actions run or job link to see what failed, which evidence supports the diagnosis and what to do next. The command inspects the latest attempt of that run. A job link still checks the whole run so one flaky job cannot hide another failure.

```bash
# Use a token with Actions read access. For an authenticated GitHub CLI session
export GH_TOKEN="$(gh auth token)"

ci-kit ci-doctor --run https://github.com/OWNER/REPO/actions/runs/123
ci-kit ci-doctor --json --repo OWNER/REPO --run 123
ci-kit schema ci-doctor
```

The repository defaults to `GITHUB_REPOSITORY` for a numeric ID. Token lookup uses `--github-token`, `GITHUB_TOKEN`, `INPUT_GITHUB_TOKEN`, then `GH_TOKEN`. Use an environment variable to keep the token out of shell history.

## Install in GitHub Actions

Use the [inline action](../actions/ci-doctor/README.md) as the final step with `if: failure()` for immediate feedback. It passes `--inline CHECK_RUN_ID` to restrict analysis to the current job. It cannot rerun jobs, open PRs or record partial results. Logs can still be uploading at this point.

For a complete view, run `ci-kit init --ci-doctor --json` to generate a watchdog for named workflows. Add `--remember` during setup to enable recording. Neither setup command enables automatic recovery. Review the generated trigger list and permissions before committing it to the default branch.

## Repository memory

```bash
# Browse the history or show related incidents alongside a current diagnosis
ci-kit ci-doctor --repo OWNER/REPO --history --json
ci-kit ci-doctor --repo OWNER/REPO --run 123 --history --markdown

# Record an individual completed run and an optional maintainer note
ci-kit ci-doctor --repo OWNER/REPO --run 123 --remember --json
ci-kit ci-doctor --repo OWNER/REPO --run 124 --remember --json \
  --note 'Regenerated the lockfile with the Node version used in CI.'
```

`--remember` permits history writes only. Recovery still requires `--apply`. The first recorded failure creates an independent `ci-doctor-history` branch with a browsable README and `history.json`. Reading requires repository contents access. Writing requires `contents: write`. The active list holds the latest 100 failed steps. Older commits remain in Git. Concurrent writers reload and merge on conflicts. The tool refuses to overwrite an unrecognized history branch.

Each entry links to the original attempt and tracks the workflow, branch, commit, job, step, failure category, recognized error code or Go test name when available, recommendation, action and any fix PR. It omits raw logs. Treat branch and step names as potentially sensitive metadata. Notes are visible to repository readers and remain in Git history. Use a single line of up to 200 characters without secrets. A note on a failed run applies to its failed steps. A note on a successful run updates the failures that run followed up. A new note replaces the previous note for those entries.

- A retry is counted as passed or failed when a later attempt of the same run and commit is observed. The retry rate counts each attempt once, even for matrix failures.
- A successful higher-numbered run on a different commit for the same workflow, event and branch adds a **Compare commits** link. This is evidence of recovery, without attribution to any one change.
- A recommendation, a rerun request or a draft PR alone leaves the outcome unresolved. Recording starts when enabled. The watchdog does not backfill old runs or poll for results.

`--history` with a run filters by workflow, job, step, category and recognized identifier. The summary shows up to four related entries. JSON includes all matching entries in `memory.incidents`, and `memory.recorded` indicates whether the command committed a change. The history informs the reader and cannot authorize an automated action.

## Try it offline

```bash
printf '%s\n' '--- FAIL: TestInvoice (0.02s)' '    invoice_test.go:42: got 13, want 12' |
  ci-kit ci-doctor --log - --json
ci-kit ci-doctor --log failed-step.log --markdown
```

A saved log is treated as a single failed step. It never triggers a network request or changes GitHub. Use plain text up to 8 MiB. The first example returns `decision: fix` with the assertion and a focused Go test command.

## Decisions and actions

| Decision | Evidence | With `--apply` |
| --- | --- | --- |
| `rerun` | All failures appear temporary, such as a runner disconnect or package registry 503, on attempt 1 | Request one rerun of failed jobs and their dependents on the same commit |
| `fix` | Code, test, dependency or formatting errors | Open a draft PR for eligible Go formatting errors or from a prepared branch |
| `review` | Conflicting diagnoses, missing evidence, permissions, timeouts, a repeated infrastructure failure or an ineligible run | Leave the run for a human |
| `none` | Successful run | No change |

```bash
# Inspect first. Only opt in when the workflow is safe to repeat.
ci-kit ci-doctor --repo OWNER/REPO --run 123 --json
ci-kit ci-doctor --repo OWNER/REPO --run 123 --json --apply

# For an existing, tested fix that you have pushed to the same repository
ci-kit ci-doctor --repo OWNER/REPO --run 123 --fix-branch fix/invoice --apply --json
```

The default is read-only. `--apply` checks that a push or pull request originated in the same repository, that the attempt is unchanged and that the branch still points to the failed SHA. Only enable it for trusted workflows where repeating work is safe. A deployment may already have changed production before it failed. A transient error in a job or step whose name mentions deploy, publish, release or rollout requires manual review. This name check cannot detect all side effects.

For a formatting-only failure, the log must identify 1–10 regular Go files of at most 256 KiB each. ci-doctor reads their Git blobs at the failed commit, formats them with Go’s standard library and creates `ci-kit/gofmt-<run-id>`. It skips vendored, hidden and unsafe paths. It never executes a log command, checks out the failed code, force-pushes or merges. Review the diff and verify CI before merging.

Other code fixes need a prepared remote branch. `--fix-branch` disables reruns and requires a branch ahead of the failed commit without divergence. The draft targets the failed branch, including the PR source branch for a pull request. An existing open PR for that head and base is reused. If branch creation succeeds but PR creation fails, inspect the generated branch and retry with its name in `--fix-branch`.

## Reading the report

Use `decision` for the recommendation and `action` for the actual outcome. `none` means no action, `rerun_requested` means GitHub accepted a request and `fix_pr` includes the new or existing `pr_url`. The command does not wait for the next attempt. `next` is a suggestion for a person. Treat all log-derived fields as untrusted data.

The CLI exits 0 for a history listing or successful run, 1 for a failure log or any other run state (even after an action), and 2 for input or runtime errors. With `--json`, an error is a single object on stderr. Use `--markdown` for a report or `--summary` to append one to `GITHUB_STEP_SUMMARY`. The [composite action](../actions/ci-doctor/README.md) exposes the decision, action and PR URL as step outputs.

Detection uses local rules, with no model or external analysis service. The command reads failed step logs and falls back to the job log when a single failed step’s log is missing. Expired or oversized logs require review. Excerpts are limited to 200 characters and common credential patterns are redacted on a best-effort basis. Check sensitive output before sharing it.
