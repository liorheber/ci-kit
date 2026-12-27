# ci-doctor

Paste a GitHub Actions run or job link to see what failed, which evidence supports the diagnosis and what to do next. The command inspects the latest attempt of that run by default. Use `--run 123 --attempt 1` for the original failure even after a retry. Attempt selection is read-only and supports `--history` for context. It cannot be combined with inline diagnosis, writes or automatic recovery. A job link still checks the whole run so one flaky job cannot hide another failure.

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

## Model-assisted diagnosis

Run `ci-kit init --ci-doctor --ai --remember --retention-days 90 --json` to generate a watchdog that consults the repository’s history, records new outcomes and cleans up old entries. Set a repository secret for each provider you want. The generated workflow limits model use to runs from this repository. It leaves automatic recovery disabled.

For a single diagnosis, set the corresponding environment variables and run one of these commands.

```bash
# One Vercel AI Gateway key can cover both roles
ci-kit ci-doctor --repo OWNER/REPO --run 123 --ai --history --json

# Require a specific pair and include a short source excerpt
ci-kit ci-doctor --repo OWNER/REPO --run 123 --ai --history --source \
  --llm anthropic --jev typesafe --json

# Send filtered diagnostics from a saved log to OpenAI alone
ci-kit ci-doctor --log failed-step.log --ai --llm openai --jev off --json
```

| Role | Provider | Secret | Default model |
| --- | --- | --- | --- |
| Diagnosis | `openai` | `OPENAI_API_KEY` | `gpt-5.4-mini` |
| Diagnosis | `anthropic` | `ANTHROPIC_API_KEY` | `claude-sonnet-4-6` |
| Diagnosis | `vercel` | `AI_GATEWAY_API_KEY` | `openai/gpt-5.4-mini` |
| Jev scoring | `typesafe` | `TYPESAFE_API_KEY` or `JEV_API_KEY` | `jev-latest` |
| Jev scoring | `vercel` | `AI_GATEWAY_API_KEY` | `typesafe-ai/jev-1.16.0` |

With `--ai`, `--llm auto` and `--jev auto` select the first configured provider in each group above. A single direct key runs just that role. To require both checks, specify both providers. Set either role to `off` to disable it. Use `--model` and `--jev-model` to override model IDs. Each investigation makes at most one request per role. There is no provider switch after a failed request. Successful runs and history listings require no model calls.

The LLM proposes a likely cause, a specific fix and a verification step. Jev independently scores whether a same-commit retry is safe and whether a repository change is needed. Inspect `analysis.diagnosis`, `analysis.scores` and provider errors in JSON. Model output is advice for review. The tool never executes the suggested commands or commits model-generated code.

Local rules limit what `--apply` can do. Each selected check must support that action. The LLM must agree and Jev must score the proposed action at least 0.80 and the alternative at most 0.20. These are conservative policy thresholds. When a requested check is unavailable, both keys are absent, evidence is incomplete or the models disagree, review the findings manually. History can still record the outcome.

### Data shared with providers

Model requests require `--ai`. They can incur charges. Each provider receives the attempt and status, up to six failed job and step names, categories, a primary excerpt and up to five diagnostic lines per failure. With `--history` or `--remember`, requests include counts of related outcomes and up to three distinct maintainer notes with their observed outcomes. Diagnostics are limited to 200 characters per line. CI Doctor skips echoed GitHub script groups and masks known keys and common credential patterns. Redaction is best effort. Enable this only for workflows and data you can share with the selected providers.

`--source` additionally sends the LLM up to nine lines around the first eligible file location in a build, test or lint diagnostic. It requires `contents: read`. The tool reads a regular source file up to 256 KiB through the Git tree at the failed SHA. It skips forks, hidden paths, symlinks and vendored dependencies. If a snippet is unavailable, diagnosis continues with log evidence. `analysis.source` identifies the location or explains that no excerpt was available. A log can influence which file is selected, so use this only for trusted workflows. The model may quote source in its response.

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

`--history` with a run filters by workflow, job, step, category and recognized identifier. The summary shows up to four related entries. JSON includes all matching entries in `memory.incidents`, and `memory.recorded` indicates whether the command committed a change. The tool checks this history before deciding what to do. With at least two observed failed retries and no passing retry among related attempts, it requests manual review. History alone cannot authorize an action. `memory.outcomes` counts attempts once across matrix failures. The branch stores observed results and maintainer notes. Model explanations and source excerpts stay out of the ledger.

### Clean up old records

```bash
# Preview the entries that would expire and the history that would remain
ci-kit ci-doctor --repo OWNER/REPO --history --retention-days 90 --json

# Save the cleanup on ci-doctor-history
ci-kit ci-doctor --repo OWNER/REPO --history --retention-days 90 --remember --json
```

Age cleanup is disabled by default. Set `--retention-days` to a positive number to expire records whose original failure is older than that many days and has an observed follow-up. The preview lists candidates in `memory.expiring`. Check `memory.pruned` for the count and `memory.recorded` for whether an update was committed. Age cleanup preserves unresolved incidents, notes and unparseable dates. The separate 100-entry limit still applies when recording new failures. Older Git commits remain accessible. For ongoing cleanup, pass the same retention period with `--run ... --remember` or set the watchdog’s `retention-days` input.

## Try it offline

```bash
printf '%s\n' '--- FAIL: TestInvoice (0.02s)' '    invoice_test.go:42: got 13, want 12' |
  ci-kit ci-doctor --log - --json
ci-kit ci-doctor --log failed-step.log --markdown
```

A saved log is treated as a single failed step. It stays offline unless you explicitly add `--ai`. It cannot change GitHub. Use plain text up to 8 MiB. The first example returns `decision: fix` with the assertion and a focused Go test command.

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

Detection starts with local rules. Model review is opt-in. The command reads failed step logs and falls back to the job log when a single failed step’s log is missing. Expired or oversized logs require review. Excerpts are limited to 200 characters and common credential patterns are redacted on a best-effort basis. Check sensitive output before sharing it.
