# PR brief for GitHub Actions

Update a single PR comment with ranked review targets, links to the changed lines, importers and related tests. The reviewer can expand the file inventory and checklist. See the [CLI guide and JSON contract](../../docs/pr-brief.md) for the matching rules and limits.

```yaml
name: PR brief
on:
  pull_request:
    types: [opened, synchronize, reopened, edited]

permissions:
  contents: read
  pull-requests: write

jobs:
  brief:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4
        with:
          fetch-depth: 0
          persist-credentials: false
      - uses: liorheber/ci-kit/actions/pr-brief@v0.6.1
        id: brief
```

Full history allows the tool to compare the PR head with its merge base, even when checkout selects a merge commit.

`base`, `head`, `title` and `body` override the event values. `github-token` defaults to `github.token`. Forks with read-only tokens can still print the plan. Avoid giving untrusted pull requests write credentials or model secrets.

| Step output | Meaning |
| --- | --- |
| `steps.brief.outputs.files` | Number of changed files |
| `steps.brief.outputs.test-gaps` | Source paths without a matching test update. Check coverage separately. |
| `steps.brief.outputs.comment` | `posted`, `updated`, `skipped` or an error message |

## Optional model review

Add these inputs in a trusted job to use one Vercel AI Gateway secret for advice and Jev priority scoring.

```yaml
      - uses: liorheber/ci-kit/actions/pr-brief@v0.6.1
        id: brief
        with:
          ai: 'true'
          ai-gateway-api-key: ${{ secrets.AI_GATEWAY_API_KEY }}
```

For direct providers, pass `openai-api-key` or `anthropic-api-key` for advice and `typesafe-api-key` for Jev. Set `llm` to `auto`, `openai`, `anthropic`, `vercel` or `off`. Set `decision-provider` to `auto`, `typesafe`, `vercel` or `off`. Override model IDs with `model` and `decision-model`. Both providers default to automatic selection when `ai` is enabled.

[Check what leaves the runner](../../docs/pr-brief.md#optional-model-review) before enabling model calls. Advice and scores appear in the PR comment and never block a merge.

[Installation and version pinning](../../README.md#github-actions) · [All commands](../../README.md#commands)

## Review reports

Set `report-dir: tmp/reports` on the source action to save Markdown and both SVG themes. For inline images, [configure trusted publishing](../../docs/reports.md#inline-images) before enabling `publish-assets: "true"`.
