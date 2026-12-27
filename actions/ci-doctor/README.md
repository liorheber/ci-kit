# CI doctor for GitHub Actions

## As the last step of a job

```yaml
- if: failure()
  uses: liorheber/ci-kit/actions/ci-doctor@v0.4.0
```

Give the job `actions: read`. The tagged action downloads the verified release executable. No Go setup is required. The action automatically selects the current job using its check run ID. It reports earlier failed steps in the job summary and provides a follow-up command. If GitHub has not published a log yet, the report says so. A lost runner cannot execute a final step.

Inline mode is read-only. Add `with: { memory: read }` and `contents: read` to see similar recorded failures alongside the diagnosis.

## As a repository watchdog

Generate a separate workflow to inspect all jobs after completion. This also covers cases where the original runner could not finish. Pick one setup command.

```bash
# Diagnosis with read access to existing history
ci-kit init --ci-doctor --json

# Also save failures and follow-up outcomes on a dedicated branch
ci-kit init --ci-doctor --remember --json

# Also enable model review and clean up old records with follow-ups
ci-kit init --ci-doctor --remember --ai --retention-days 90 --json
```

Review `.github/workflows/ci-doctor.yml`, verify the pinned action commit and commit the file on the default branch. The installer reads the names of existing workflows and skips its own name. Add names for any unnamed workflows and update the list when adding new ones. The source build reports an error if no named workflows are available. Use `ci-kit init --ci-doctor --dry-run --json` to preview the list. Existing files are left alone unless you use `--force`. If you already installed the watchdog, review local edits before regenerating.

With memory enabled, the generated workflow uses `actions: read` and `contents: write`. It observes successful completions as well as failures from the same repository. A success updates history only when it provides new information. The watchdog never needs to check out the triggering branch. Keep untrusted code and artifacts out of this privileged workflow.

## Add model review

For both diagnosis and Jev scoring with one secret, use the following inputs in a trusted watchdog. With `memory: read`, the model review uses related outcomes and recent maintainer notes. Select `memory: write` and grant `contents: write` to also learn from completed runs.

```yaml
- uses: liorheber/ci-kit/actions/ci-doctor@v0.4.0
  with:
    ai: 'true'
    ai-gateway-api-key: ${{ secrets.AI_GATEWAY_API_KEY }}
    memory: read
```

For direct providers, pass `openai-api-key` or `anthropic-api-key` for diagnosis and `typesafe-api-key` for Jev. The generated `--ai` watchdog references all four secrets and limits the trigger to this repository. Auto selection uses available keys. Set `llm` and `jev` to specific providers to require both. Missing or failed required checks block automated recovery.

Use model credentials only in trusted jobs. For inline use, earlier steps share the runner. Prefer the separate watchdog for jobs that run untrusted code. Review [what goes to providers](../../docs/ci-doctor.md#data-shared-with-providers) before enabling model calls.

## Inputs and outputs

| Input | Default | Purpose |
| --- | --- | --- |
| `attempt` | Latest | With a source build, use `${{ github.event.workflow_run.run_attempt }}` in a read-only watchdog to diagnose the exact failed attempt even during a retry. |
| `run-id` | Triggering workflow run, otherwise inline | Inspect the latest attempt of a specific run in the current repository |
| `github-token` | `github.token` | Token used for GitHub requests |
| `memory` | `off` | `read` shows similar incidents, `write` also records completed results |
| `retention-days` | `0` | With `memory: write`, remove older entries with observed follow-ups and no notes from active history |
| `ai` | `false` | Send filtered evidence and related outcomes to configured model providers |
| `llm` / `jev` | `auto` | Diagnosis via `openai`, `anthropic` or `vercel` and scoring via `typesafe` or `vercel`. Either role can be `off` |
| `model` / `jev-model` | Empty | Override the selected providers’ model IDs |
| `openai-api-key` / `anthropic-api-key` | Empty | Direct diagnosis credentials |
| `typesafe-api-key` | Empty | Direct Jev credential |
| `ai-gateway-api-key` | Empty | Vercel AI Gateway credential for either or both roles |
| `source` | `false` | With `ai` and `contents: read`, send up to nine lines from the failed commit to the LLM |
| `apply` | `false` | Allow the recommended action if eligible |
| `fix-branch` | Empty | Existing tested remote branch for a draft PR. Disables reruns |
| `version` | Empty | Use the matching release for a full version tag, override with a binary tag or choose `source` |

The action writes a linked job summary. An investigated failure completes the step successfully while preserving the original job failure. Input errors and GitHub API errors fail the step.

Read `steps.doctor.outputs.decision` for `rerun`, `fix`, `review` or `none` after giving the step `id: doctor`. Read `steps.doctor.outputs.action` for `none`, `rerun_requested` or `fix_pr`. The `pr-url` output is empty unless a PR was found or created.

## Opt in to recovery

Use `with: { apply: 'true' }` in the watchdog only for workflows whose failed jobs and dependents can safely run again. Restrict the trigger to trusted workflows. Keep the diagnostic workflow itself out of the trigger list.

- Reruns need `actions: write` and `contents: read`.
- Draft PRs require `pull-requests: write` and permission for GitHub Actions to create PRs. Automatic formatting also requires `contents: write`.
- Grant both sets of permissions to allow either outcome. With fewer permissions, a requested write can fail.

See [history, decision rules and limits](../../docs/ci-doctor.md) for details.

[Installation and version pinning](../../README.md#github-actions) · [All commands](../../README.md#commands)

## Review reports

Set `report-dir: tmp/reports` on the source action to save Markdown and both SVG themes. [CI Doctor reports](../../docs/reports.md) stay in the job summary and the selected directory.
