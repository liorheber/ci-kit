# jev-lint

Pull request linter with two layers:

1. **Deterministic rules** run first, at zero model cost. They check only changed files and lines for forbidden patterns, layer boundaries, deprecated tokens, paired-file requirements, and file-size guards.
2. **Jev / System One rules** run only when an API key is configured. The command sends the pull request diff once as shared `state` and asks a batch of typed `noul`, `choice`, or `score` questions in one `POST /v1/systemone` call.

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
      - uses: liorheber/ci-kit/actions/jev-lint@v0.2.0
        with:
          github-token: ${{ github.token }}
          api-key: ${{ secrets.JEV_API_KEY }}
```

`api-key` is optional. You can also set `JEV_API_KEY`. Point `base-url` at any `/v1/systemone`-compatible endpoint. The default model is `jev-latest`.

## Config

Create `.ci-kit.yml` with `ci-kit init`, or keep `.github/jev-lint.yml`:

```yaml
version: 1
forbidden:
  - id: no-moment
    pattern: "from ['\"]moment['\"]"
    message: Use a maintained date library instead of moment.
    paths: ["src/**"]
layers:
  - name: ui
    paths: ["src/ui/**"]
    cannot_import: ["src/db/**"]
    message: UI modules cannot import the database layer.
pairs:
  - id: schema-docs
    when_changed: ["**/schema.sql", "**/openapi.yaml"]
    require_changed: ["docs/**", "**/*.md"]
    message: Schema or API changes require a docs update.
limits:
  - id: max-file-lines
    max_lines: 800
    paths: ["**/*.go"]
    severity: warning
jev:
  model: jev-latest
  rules:
    - id: swallowed-errors
      type: noul
      instructions: Does this change swallow errors silently?
      message: This change appears to swallow errors silently.
      fail_threshold: 0.85
      warn_threshold: 0.65
```
