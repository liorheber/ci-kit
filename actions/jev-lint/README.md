# jev-lint

This action preserves the original command, the `jev-skipped` output and the sticky comment. For new workflows, use [lint](../lint/README.md). The [migration guide](../../docs/lint.md#migration) covers configuration and JSON.

Pull request linter with two layers:

1. **Deterministic rules** run first, at zero model cost. They check only changed files and lines for forbidden patterns, layer boundaries, deprecated tokens, paired-file requirements, and file-size guards. Built-in presets (`go`, `typescript`, `security`, `migrations`, `ci-workflows`) load from `presets:` in `.ci-kit.yml`.
2. **Jev / decision-model rules** run only when an API key is configured. The command sends the pull request diff once as shared `state` and asks a batch of typed questions in one `POST /v1/systemone` or `POST /v1/evaluate` call.

If no key is set, deterministic rules still run and Jev is skipped.

## Usage

```yaml
name: Jev lint
on:
  pull_request:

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
      - uses: liorheber/ci-kit/actions/jev-lint@v0.6.0
        with:
          github-token: ${{ github.token }}
        env:
          TYPESAFE_API_KEY: ${{ secrets.TYPESAFE_API_KEY }}
          AI_GATEWAY_API_KEY: ${{ secrets.AI_GATEWAY_API_KEY }}
```

`api-key` is optional. Direct TypeSafe uses `TYPESAFE_API_KEY` or `JEV_API_KEY`. Vercel AI Gateway uses `AI_GATEWAY_API_KEY` and `POST /v1/evaluate` unless `base-url` points at `/typesafe`. The default TypeSafe model is `jev-latest`. The default Gateway model is `typesafe-ai/jev-1.16.0`.

## Config

Create `.ci-kit.yml` with `ci-kit init`, or keep `.github/jev-lint.yml`:

```yaml
version: 1
presets: [go, security]
forbidden:
  - id: no-moment
    pattern: "from ['\"]moment['\"]"
    message: Use a maintained date library instead of moment.
    paths: ["src/**"]
jev:
  rules:
    - id: swallowed-errors
      type: noul
      instructions: Does this change swallow errors silently?
      message: This change appears to swallow errors silently.
      fail_threshold: 0.85
      warn_threshold: 0.65
jev_rules:
  - id: risky-migration
    description: Flag unsafe schema changes without a safe rollout path
    fail_threshold: 0.75
    warn_threshold: 0.50
    questions:
      - question: "Does this diff alter or drop an existing database column or table?"
        weight: 0.50
      - question: "Does this change lack a safe default or backfill for existing rows?"
        weight: 0.35
      - question: "Is a rollback plan or migration test missing from this PR?"
        weight: 0.15
```

[Installation and version pinning](../../README.md#github-actions) · [All commands](../../README.md#commands)
