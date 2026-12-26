# ci-kit

CI tools by Lior Heber. One Go binary covers visual diffs, deterministic and Jev lint, pull request briefs, and GitHub Actions failure diagnosis.

Website: [https://ci-kit.com](https://ci-kit.com)

Support: [Buy Me a Coffee](https://buymeacoffee.com/liorheber)

Buy tools that need durable state: production error tracking, long-lived visual review history, identity, billing. Build the checks that are already a function of the pull request. Those checks belong next to the code, they fail the same way on every runner, and they do not create a second source of truth.

`ci-kit` is that second category. Prefer git diff, import scanning, and pixel math over a hosted dashboard. `jev-lint` runs `$0` changed-line rules first, then optionally asks a System One decision model typed questions. `pr-brief` needs no API key.

## 10-second start

```bash
curl -fsSL https://raw.githubusercontent.com/liorheber/ci-kit/main/scripts/install.sh | sh
ci-kit init
ci-kit jev-lint --base origin/main
ci-kit pr-brief --base origin/main
```

## Install

**Release binary** (recommended; no Go toolchain required)

```bash
curl -fsSL https://raw.githubusercontent.com/liorheber/ci-kit/main/scripts/install.sh | sh
```

Linux and macOS, amd64 and arm64. Prebuilt single binary. `visual-diff` screenshots with system Chrome or Chromium. If the browser is missing, the command exits with an install hint.

**GitHub Action**

```yaml
- uses: liorheber/ci-kit@v0
  with:
    command: jev-lint
    github-token: ${{ github.token }}
```

**Agent `SKILL.md`**

Agents: read [`skills/ci-kit/SKILL.md`](skills/ci-kit/SKILL.md). Prefer `--json` and `ci-kit schema <command>` before parsing.

**From source**

```bash
go install github.com/liorheber/ci-kit/cmd/ci-kit@latest
```

## Commands

| Command | What it does |
| --- | --- |
| `ci-kit visual-diff` | Diffs the PR, maps changed UI files to Storybook stories through the import graph, screenshots base vs head, pixel-diffs, writes artifacts |
| `ci-kit jev-lint` | Runs deterministic `.ci-kit.yml` rules on changed lines, then optional batched decision-model questions |
| `ci-kit pr-brief` | Writes **Why this happened** and **How it's happening** from issues, commits, layers, blast radius, and risk zones |
| [`ci-kit ci-doctor`](docs/ci-doctor.md) | Reads failed Actions logs, explains the cause and recommends a rerun, a fix PR or manual review |
| `ci-kit init` | Inspects the repo and scaffolds a tailored `.ci-kit.yml` plus `.github/workflows/ci-kit.yml` |
| `ci-kit schema [command]` | Prints the JSON output schema so agents can self-discover |
| `ci-kit version` | Prints version |

Exit codes: `0` pass, `1` findings or visual diff exceeded threshold, `2` invalid config or runtime error.

### visual-diff

```bash
# Scope to stories touched by the PR, using built Storybook dirs
ci-kit visual-diff --base origin/main --base-dir storybook-base --head-dir storybook-head

# Escape hatch: every story
ci-kit visual-diff --all --base-dir storybook-base --head-dir storybook-head

# Agent / local inspect
ci-kit visual-diff --json --dry-run --base origin/main
```

`--dry-run` reports selected stories without launching Chrome, even when UI files changed and no Storybook index is present. `--base-png` / `--head-png` diffs two PNGs directly. `--help` prints command flags and exits 0.

### jev-lint

```bash
ci-kit jev-lint --base origin/main
ci-kit jev-lint --json --base origin/main
```

No key: deterministic rules still run, Jev is skipped.

#### Direct TypeSafe

```bash
export TYPESAFE_API_KEY=...   # or JEV_API_KEY
ci-kit jev-lint --provider typesafe --base origin/main
```

Default endpoint: `POST https://api.typesafe.ai/v1/systemone`. Default model: `jev-latest`. Questions use TypeSafe `noul` / `choice` / `score`.

#### Vercel AI Gateway

```bash
export AI_GATEWAY_API_KEY=...
ci-kit jev-lint --provider vercel --base origin/main
ci-kit jev-lint --provider vercel --zero-data-retention --base origin/main
```

Default endpoint: `POST https://ai-gateway.vercel.sh/v1/evaluate` with `boolean` / `choice` / `score`, `Authorization: Bearer $AI_GATEWAY_API_KEY`, and model `typesafe-ai/jev-1.16.0`. Optional `jev.zero_data_retention: true` is sent as `providerOptions.gateway.zeroDataRetention`.

TypeSafe-compat mode on the Gateway:

```bash
ci-kit jev-lint --provider vercel --base-url https://ai-gateway.vercel.sh/typesafe
```

That path speaks `POST /typesafe/v1/systemone` with TypeSafe `noul` shapes. One `AI_GATEWAY_API_KEY` covers Jev or any other evaluation model, BYOK, ZDR, and Gateway observability logs.

If `AI_GATEWAY_API_KEY` is set, `jev-lint` auto-selects the Vercel provider. If only `TYPESAFE_API_KEY` or `JEV_API_KEY` is set, it uses TypeSafe directly.

#### Custom endpoint

```bash
ci-kit jev-lint --provider custom --base-url https://eval.examplecorp.com --api-key-env EVAL_API_KEY
```

`--base-url` may point at `/v1/systemone` (TypeSafe format) or `/v1/evaluate` (Gateway format). Repository `.ci-kit.yml` cannot redirect `jev.base_url`; use `--base-url` or `JEV_BASE_URL`.

### Weighted multi-question rules

Single-question shorthand still works. A rule can also ask several free-text questions and gate a weighted composite score:

```yaml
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

All sub-questions across active rules are batched into one forward pass, keyed as `<rule_id>__q<index>`. `score = sum(w_i * p_i) / sum(w_i)`. Set `invert: true` on a protective question so a "yes" reduces risk (`1 - p`). Human output and `--json` include the composite score and each question's weight and probability.

### pr-brief

```bash
ci-kit pr-brief --base origin/main
ci-kit pr-brief --markdown --base origin/main
ci-kit pr-brief --json --base origin/main
ci-kit pr-brief --comment --base origin/main
```

### ci-doctor

Add a final step to a job with Actions read access for immediate, read-only feedback.

```yaml
- if: failure()
  uses: liorheber/ci-kit/actions/ci-doctor@main
```

For a repository-wide watchdog that remembers outcomes, generate the workflow and review it before committing. Use `--history` to browse earlier incidents or find similar failures.

```bash
ci-kit init --ci-doctor --remember --json
ci-kit ci-doctor --repo OWNER/REPO --history --json
ci-kit ci-doctor --run https://github.com/OWNER/REPO/actions/runs/123 --history --json
ci-kit ci-doctor --log failed-step.log --json
```

Enable [model-assisted diagnosis](docs/ci-doctor.md#model-assisted-diagnosis) with `ci-kit init --ci-doctor --ai --remember --retention-days 90 --json`. A Vercel AI Gateway key covers both roles. You can also pair OpenAI or Anthropic with TypeSafe. The LLM suggests a cause, fix and verification step. Jev scores retry safety and the evidence for a code change. Both use related history when enabled. Model calls and age cleanup are opt-in.

The optional `ci-doctor-history` branch records failures, observed retry results and links to later green commits. Omit `--remember` for a read-only watchdog. Set `GITHUB_TOKEN` or `GH_TOKEN` for logs. Reports link to the failed steps and include evidence and next steps. By default the command only reads. With `--apply`, it can retry transient failures once or open a draft fix PR for Go formatting errors. Use `--fix-branch` for a prepared fix. [Decision rules](docs/ci-doctor.md) · [GitHub Actions setup](actions/ci-doctor/README.md)

## How to generate lint rules

1. Run `ci-kit init`. It inspects `go.mod`, `package.json`, SQL or migration folders, `.github/workflows/`, and Storybook configs, then enables the matching presets.
2. Keep or edit `presets:` in `.ci-kit.yml`. Built-in presets are `go`, `typescript`, `security`, `migrations`, and `ci-workflows`. Each preset mixes `$0` deterministic rules with optional Jev questions.
3. Override a preset rule by repeating its `id`. Drop one with `disable: [rule-id]` or `disabled: true`.
4. Add repo-specific deterministic rules first: `forbidden`, `layers`, `tokens`, `pairs`, `limits`.
5. Add Jev rules only for questions a regex cannot settle. Prefer one calibrated `noul` question, or a weighted `questions:` list when the risk is a combination of checks.

Agent workflow for mining rules from `AGENTS.md` or PR review history:

1. Read `AGENTS.md`, `CONTRIBUTING`, and recent review comments. List repeated "please don't" and "always include" notes.
2. Turn anything a changed line can prove into a deterministic rule (`forbidden`, `pairs`, `layers`). These stay free and stable.
3. Turn judgment calls into Jev questions with `fail_threshold` / `warn_threshold`. Use a weighted list when several independent checks should add up.
4. Put the YAML in `.ci-kit.yml`, run `ci-kit jev-lint --json --base origin/main`, and tighten thresholds from the reported probabilities.
5. Keep secrets out of the YAML. Point CI at `TYPESAFE_API_KEY` or `AI_GATEWAY_API_KEY`.

## AgentEx

Every command accepts `--json` with a stable schema, no ANSI, and the exit codes above.

```bash
ci-kit schema
ci-kit schema jev-lint
ci-kit jev-lint --json --base origin/main
```

Agents: read [`AGENTS.md`](AGENTS.md) and [`skills/ci-kit/SKILL.md`](skills/ci-kit/SKILL.md).

## GitHub Actions

Checkout with `fetch-depth: 0`. Grant `pull-requests: write` for the sticky comment. This repository dogfoods both commands on every pull request in [`.github/workflows/pr-checks.yml`](.github/workflows/pr-checks.yml).

```yaml
- uses: liorheber/ci-kit/actions/jev-lint@v0.2.0
  with:
    github-token: ${{ github.token }}
    api-key: ${{ secrets.JEV_API_KEY }}
```

```yaml
- uses: liorheber/ci-kit/actions/pr-brief@v0.2.0
  with:
    github-token: ${{ github.token }}
```

```yaml
- uses: liorheber/ci-kit/actions/visual-diff@v0.2.0
  with:
    base-dir: storybook-base
    head-dir: storybook-head
    github-token: ${{ github.token }}
```

Copy-paste workflows: [ci-doctor](actions/ci-doctor/README.md), [visual-diff](actions/visual-diff/README.md), [jev-lint](actions/jev-lint/README.md), [pr-brief](actions/pr-brief/README.md).

## Benchmarks

Numbers below are measured on this repository's Linux amd64 build. They are filled from real commands, never estimated.

Measured on Linux amd64 with Go 1.22.2. Commands: `go build -trimpath -ldflags '-s -w'`, 30× `ci-kit version`, `scripts/e2e.sh`, `go test -race ./...`, `go test -coverprofile`.

| Measurement | Value |
| --- | --- |
| linux/amd64 stripped binary size | 6721796 bytes |
| `ci-kit version` wall time, median of 30 | 2.24 ms |
| `ci-kit pr-brief` fixture repo | 20 ms |
| `ci-kit jev-lint` deterministic fixture | 19 ms |
| `ci-kit jev-lint` mocked `/v1/systemone` | 21 ms |
| `ci-kit visual-diff` story scoping `--dry-run` | 18 ms |
| `ci-kit visual-diff` identical PNG pair | 13 ms |
| `ci-kit visual-diff` Chrome capture, 1 scoped story | 756 ms |
| `go test -race -count=1 ./...` | 31567 ms, 66 tests, exit 0 |
| statement coverage | 74.8% |

## Develop

```bash
go test -race ./...
go vet ./...
go build -o ci-kit ./cmd/ci-kit
./scripts/e2e.sh
```

Go 1.22 or newer.

## License

MIT. See [LICENSE](LICENSE).
