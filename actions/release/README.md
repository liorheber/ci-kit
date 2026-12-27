# Release notes for GitHub Actions

Check what changed before a merge or maintain a draft from a trusted release branch. [Read the CLI guide](../../docs/release.md) for detection rules, model data and memory. [All inputs and outputs](action.yml) are optional.

## Review a PR

```yaml
name: Release preview
on:
  pull_request:
    types: [opened, synchronize, reopened, edited]
permissions:
  contents: read
  pull-requests: read
jobs:
  review:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4
        with:
          fetch-depth: 0
          persist-credentials: false
      - uses: liorheber/ci-kit/actions/release@v0.4.0
        id: release
        with:
          audience: developers
```

The action reads the PR number from the event, checks the committed changes and writes a job summary. It does not post a comment. Set `check: "true"` to fail on blockers **or an empty selection**, including internal-only changes excluded by this audience. Use `audience: internal` if routine maintenance should get a note too.

To classify trusted PRs, set `pull-requests: write`, add `labels: "true"` and optionally enable Jev. For a trusted workflow, replace the release step with the following. Keep fork runs read-only and secret-free. Avoid running untrusted code with a privileged token.

```yaml
      - uses: liorheber/ci-kit/actions/release@v0.4.0
        if: github.event.pull_request.head.repo.full_name == github.repository
        with:
          labels: "true"
          ai: "true"
          llm: "off"
          decision-provider: typesafe
          typesafe-api-key: ${{ secrets.TYPESAFE_API_KEY }}
```

The tool creates missing managed labels and reconciles the selected PR. Reserve these names for the action. Other labels remain untouched.

- `release:feature`, `release:fix`, `release:change`, `release:docs`, `release:internal`
- `release:user-facing`, `release:breaking-change`, `release:migration-required`, `release:flagged`, `release:deprecated`, `release:review`

The migration label indicates a compatibility change that requires instructions. The review label highlights missing guidance, incomplete comparisons, model concerns or rejected copy. The action checks the PR head again before applying labels. GitHub label writes are separate requests. Rerun after partial failures.

## Maintain a release draft

Use this on a trusted branch after setting the repository variable `NEXT_RELEASE_TAG` to a version such as `v1.3.0`. Update the variable after publication. Only enable model sharing when authorized. Remove the AI inputs for local analysis.

```yaml
name: Prepare next release
on:
  push:
    branches: [main]
permissions:
  contents: write
concurrency:
  group: release-draft-${{ vars.NEXT_RELEASE_TAG }}
  cancel-in-progress: false
jobs:
  draft:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4
        with:
          fetch-depth: 0
          persist-credentials: false
      - uses: liorheber/ci-kit/actions/release@v0.4.0
        id: release
        with:
          tag: ${{ vars.NEXT_RELEASE_TAG }}
          audience: developers
          draft: "true"
          memory: write
          ai: "true"
          llm: vercel
          decision-provider: vercel
          ai-gateway-api-key: ${{ secrets.AI_GATEWAY_API_KEY }}
```

The action compares the nearest reachable first-parent version tag with HEAD. Supply `since` and `head` to override these refs. A first release can include the full history up to 256 changes. A PR preview uses `pr` instead. Run the draft job on push or dispatch.

A draft must have selected notes and pass the readiness check. A manual edit stops refresh. The action never requests publication. Serialize updates by tag and avoid concurrent manual edits while the job runs. GitHub cannot guarantee atomicity between the final ownership check and update.

## Inputs and outputs

- `edit` and `migration` accept one `SHA=text` override per line. Only use maintainer-approved values from trusted workflow inputs. The [trailer format](../../docs/release.md#control-what-readers-see) is convenient for PR authors.
- `memory` defaults to `off`. Use `read` with contents read access or `write` with contents write access to maintain the separate `ci-kit-releases` branch. Concurrent edits are rejected. Snapshots can record a blocked attempt.
- `ai` defaults to `false`. Select `llm`, `model`, `decision-provider` and `decision-model` with `ai: "true"`. Secrets use `openai-api-key`, `anthropic-api-key`, `typesafe-api-key` or `ai-gateway-api-key`. A verified AI-written draft needs both roles. See the [model contract](../../docs/release.md#optional-writing-and-classification).
- `github-token` defaults to the job token. For a full version tag the action downloads a verified executable. `version` overrides the [binary selection](../../README.md#github-actions).
- Use `steps.release.outputs.ready == 'true'` before consuming `notes`. Other outputs are `entries`, `blockers`, `labels` (comma-separated for PRs) and `draft-url`. Treat all output as data. Pass values through step environment variables instead of interpolating them into shell scripts.

## Review reports

Set `report-dir: tmp/reports` on the source action to save Markdown and both SVG themes. For inline images, [configure trusted publishing](../../docs/reports.md#inline-images) before enabling `publish-assets: "true"`. Set `comment: "true"` and `pr` to the event’s pull request number.
