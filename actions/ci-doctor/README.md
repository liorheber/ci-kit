# CI doctor for GitHub Actions

## As the last step of a job

```yaml
- if: failure()
  uses: liorheber/ci-kit/actions/ci-doctor@main
```

Give the job `actions: read` and use a runner with Go 1.22.2 or newer when building from source. The action automatically selects the current job using its check run ID. It reports earlier failed steps in the job summary and provides a follow-up command. If GitHub has not published a log yet, the report says so. A lost runner cannot execute a final step.

Inline mode is read-only. Add `with: { memory: read }` and `contents: read` to see similar recorded failures alongside the diagnosis.

## As a repository watchdog

Generate a separate workflow to inspect all jobs after completion. This also covers cases where the original runner could not finish. Pick one setup command.

```bash
# Diagnosis with read access to existing history
ci-kit init --ci-doctor --json

# Also save failures and follow-up outcomes on a dedicated branch
ci-kit init --ci-doctor --remember --json
```

Review `.github/workflows/ci-doctor.yml`, pin the action to a trusted commit containing this feature and commit the file on the default branch. The installer reads the names of existing workflows and skips its own name. Add names for any unnamed workflows and update the list when adding new ones. With no names it uses `CI` as a placeholder. Existing files are left alone unless you use `--force`. If you already installed the watchdog, review local edits before regenerating.

With memory enabled, the generated workflow uses `actions: read` and `contents: write`. It observes successful completions as well as failures from the same repository. A success updates history only when it provides new information. The watchdog never needs to check out the triggering branch. Keep untrusted code and artifacts out of this privileged workflow.

## Inputs and outputs

| Input | Default | Purpose |
| --- | --- | --- |
| `run-id` | Triggering workflow run, otherwise inline | Inspect the latest attempt of a specific run in the current repository |
| `github-token` | `github.token` | Token used for GitHub requests |
| `memory` | `off` | `read` shows similar incidents, `write` also records completed results |
| `apply` | `false` | Allow the recommended action if eligible |
| `fix-branch` | Empty | Existing tested remote branch for a draft PR. Disables reruns |
| `version` | Empty | Build the action source with Go or select a release containing ci-doctor |

The action writes a linked job summary. An investigated failure completes the step successfully while preserving the original job failure. Input errors and GitHub API errors fail the step.

Read `steps.doctor.outputs.decision` for `rerun`, `fix`, `review` or `none` after giving the step `id: doctor`. Read `steps.doctor.outputs.action` for `none`, `rerun_requested` or `fix_pr`. The `pr-url` output is empty unless a PR was found or created.

## Opt in to recovery

Use `with: { apply: 'true' }` in the watchdog only for workflows whose failed jobs and dependents can safely run again. Restrict the trigger to trusted workflows. Keep the diagnostic workflow itself out of the trigger list.

- Reruns need `actions: write` and `contents: read`.
- Draft PRs require `pull-requests: write` and permission for GitHub Actions to create PRs. Automatic formatting also requires `contents: write`.
- Grant both sets of permissions to allow either outcome. With fewer permissions, a requested write can fail.

See [history, decision rules and limits](../../docs/ci-doctor.md) for details.
