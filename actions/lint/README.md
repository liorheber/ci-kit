# Lint GitHub Action

For a complete setup including a PR review plan, copy the [offline workflow](../../internal/initcmd/templates/ci-kit.yml) or the [AI workflow](../../internal/initcmd/templates/ci-kit-ai.yml) to `.github/workflows/ci-kit.yml`. Both include a fallback policy. The AI version selects a provider from named Actions secrets for trusted PRs.

Run [repository policy checks](../../docs/lint.md) on a pull request, annotate affected lines and post inline review comments. For the lint-only example below, add a `.ci-kit.yml` such as `presets: [security, ci-workflows]` first. Checkout needs enough history to resolve both commits.

```yaml
name: Lint
on: pull_request
permissions:
  contents: read
  pull-requests: write
jobs:
  lint:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4
        with:
          fetch-depth: 0
          persist-credentials: false
      - uses: liorheber/ci-kit/actions/lint@v0.4.0
        id: policy
        with:
          offline: "true"
          explain: "true"
```

The source version groups findings by changed line in one review. The status comment summarizes results and keeps whole-PR findings separate. The pinned v0.4.0 example uses the older single comment. To try inline reviews from this checkout, use `./actions/lint` with `version: source`.

For [file selection and ignores](../../docs/lint.md#choose-checks-from-changed-files), use a revision with that feature and set `version: source` on the action. Keep the action pinned to a trusted revision. Older binaries may silently ignore new policy keys. [Validate the YAML](../../docs/lint.md#validate-the-policy) using the same revision before enabling model requests.

Set `comment: "false"` to run without comment writes and omit the write permission. Annotations and lint results still work on fork pull requests with a read-only token.

## Optional decisions

Only expose a secret on trusted workflows authorized to share the diff. Replace the example's `with` block to enable a provider.

```yaml
        with:
          provider: openai
          api-key: ${{ secrets.OPENAI_API_KEY }}
          explain: "true"
```

Use `anthropic`, `typesafe`, `vercel` or `custom` with the corresponding secret for other providers. You can also set the [provider's environment variable](../../docs/lint.md#choose-a-decision-provider) on the step. For a custom endpoint, set `base-url` and either `api-key` or `api-key-env`. A missing key skips decision rules. `offline: "true"` always skips them.

## Controls and outputs

- `base` defaults to the pull request base SHA and `head` to the PR head SHA when available. Outside a PR, `head` defaults to the checked-out commit. `config` selects a policy file. `fail-on-warning: "true"` makes warnings block the check.
- `model` overrides the provider default. `zero-data-retention` requests Gateway zero data retention. `github-token` defaults to the job token. `version` selects a compatible binary release.
- Read `steps.policy.outputs.errors`, `warnings` and `findings` for counts. Other outputs are `decision-skipped`, `decision-skip-reason`, `decision-provider` and `decision-requests`. Use `if: always()` on a subsequent reporting step to inspect outputs even when lint fails.

Run `ci-kit lint --offline --markdown --explain --base origin/main` locally to preview the review. See the [configuration examples and migration guide](../../docs/lint.md#migration).

[Installation and version pinning](../../README.md#github-actions) · [All commands](../../README.md#commands)

## Review reports

Set `report-dir: tmp/reports` on the source action to save Markdown and both SVG themes. For inline images, [configure trusted publishing](../../docs/reports.md#inline-images) before enabling `publish-assets: "true"`.
