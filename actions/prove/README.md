# Prove

Require a reviewed behavior on both commits of a pull request. A changed result or an unverified call fails the job. Prove reads the contract from the base commit even if the PR edits or deletes it.

## Before you start

1. [Save and review a call](../../docs/prove.md#require-reviewed-calls). Merge the JSONL file into the base branch before enabling this workflow.
2. Prepare a disposable Linux VM with Docker, Bash, jq and the [runtime dependencies](../../scripts/prove-runtime/README.md). Install the runtime image locally. Set the repository variable `PROVE_RUNTIME_ID` to its full `sha256:` image ID.
3. Isolate the runner from credentials, other jobs and internal services. Restrict access outside the workflow and protect changes to the workflow itself. The container runs with networking disabled. The pinned action verifies the v0.5.0 binary before running.

## Workflow

[Configure and download the workflow](https://www.ci-kit.com/#start/prove) or save this file as `.github/workflows/prove.yml`.

```yaml
name: Check behavior
on: pull_request
permissions:
  contents: read
jobs:
  prove:
    if: github.event.pull_request.head.repo.full_name == github.repository && github.actor != 'dependabot[bot]' && github.event.pull_request.user.login != 'dependabot[bot]'
    runs-on: [self-hosted, ephemeral-prove]
    timeout-minutes: 5
    steps:
      - uses: actions/checkout@11d5960a326750d5838078e36cf38b85af677262
        with:
          fetch-depth: 0
          persist-credentials: false
      - uses: liorheber/ci-kit/actions/prove@c3c4fcfbf728e92fcf6b3818254b64ccafa15cae
        with:
          image: ${{ vars.PROVE_RUNTIME_ID }}
          gate: .ci/prove.jsonl
          version: v0.5.0
```

This job skips forks and Dependabot. A skipped job gives no evidence. Test a passing change, a deliberate regression and a missing contract before requiring the job for trusted PRs. Use an independently protected workflow if contributors can modify the job.

## Inputs

| Input | Default | Purpose |
| --- | --- | --- |
| `image` | Required | Local Docker image ID. Tags and missing images fail. |
| `gate` | `.ci/prove.jsonl` | Path in the base commit. |
| `discover` | `false` | Set to `true` to include automatic discovery. Other differences and incomplete discovery can then block the job. |
| `base`, `head` | PR event SHAs | Both commits must exist locally. Supply full SHAs outside a PR event. |
| `version` | Action ref | Choose v0.5.0 or later, or `source` to build the pinned checkout. |

## Results

The job summary and outputs show `status` (`passed`, `blocked` or `incomplete`), `verified` and `changes`. A changed call can count as verified. Invalid or missing reports fail without publishing counts. The action removes the private report on exit and uploads nothing. It uses no model.

For details, [run the CLI](../../docs/prove.md#github-actions) in a private environment with the same SHAs, image and gate. Use `--recorded-only` for the default scope. Inspect `gate.cases[]`, `changes[].replay` and `skipped[]`.
