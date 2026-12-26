# ci-kit

Stateless CI tools by Lior Heber. One Go binary, three commands: changed-code visual diffs, deterministic plus Jev lint, and Why-then-How pull request briefs.

Buy tools that need durable state: production error tracking, long-lived visual review history, identity, billing. Build the checks that are already a function of the pull request. Those checks belong next to the code, they fail the same way on every runner, and they do not create a second source of truth.

`ci-kit` is that second category. Prefer git diff, import scanning, and pixel math over a hosted dashboard. `jev-lint` runs `$0` changed-line rules first, then optionally asks a System One decision model typed questions. `pr-brief` needs no API key.

## 10-second start

```bash
go install github.com/liorheber/ci-kit/cmd/ci-kit@latest
ci-kit init
ci-kit jev-lint --base origin/main
ci-kit pr-brief --base origin/main
```

## Install

**Go**

```bash
go install github.com/liorheber/ci-kit/cmd/ci-kit@latest
```

**Release binary**

```bash
curl -fsSL https://raw.githubusercontent.com/liorheber/ci-kit/main/scripts/install.sh | sh
```

Linux and macOS, amd64 and arm64. `visual-diff` screenshots with system Chrome or Chromium. If the browser is missing, the command exits with an install hint.

## Commands

| Command | What it does |
| --- | --- |
| `ci-kit visual-diff` | Diffs the PR, maps changed UI files to Storybook stories through the import graph, screenshots base vs head, pixel-diffs, writes artifacts |
| `ci-kit jev-lint` | Runs deterministic `.ci-kit.yml` rules on changed lines, then optional batched `POST /v1/systemone` questions |
| `ci-kit pr-brief` | Writes **Why this happened** and **How it's happening** from issues, commits, layers, blast radius, and risk zones |
| `ci-kit init` | Scaffolds `.ci-kit.yml` and `.github/workflows/ci-kit.yml` |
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

`--dry-run` reports selected stories without launching Chrome. `--base-png` / `--head-png` diffs two PNGs directly.

### jev-lint

```bash
ci-kit jev-lint --base origin/main
ci-kit jev-lint --json --base origin/main
JEV_API_KEY=... ci-kit jev-lint --base-url https://api.typesafe.ai
```

No key: deterministic rules still run, Jev is skipped.

### pr-brief

```bash
ci-kit pr-brief --base origin/main
ci-kit pr-brief --markdown --base origin/main
ci-kit pr-brief --json --base origin/main
```

## AgentEx

Every command accepts `--json` with a stable schema, no ANSI, and the exit codes above.

```bash
ci-kit schema
ci-kit schema jev-lint
ci-kit jev-lint --json --base origin/main
```

Agents: read [`AGENTS.md`](AGENTS.md) and [`skills/ci-kit/SKILL.md`](skills/ci-kit/SKILL.md).

## GitHub Actions

Checkout with `fetch-depth: 0`. Grant `pull-requests: write` for the sticky comment.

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

Copy-paste workflows: [visual-diff](actions/visual-diff/README.md), [jev-lint](actions/jev-lint/README.md), [pr-brief](actions/pr-brief/README.md).

## Benchmarks

Numbers below are measured on this repository's Linux amd64 build. They are filled from real commands, never estimated.

Measured on Linux amd64 with Go 1.22.2. Commands: `go build -trimpath -ldflags '-s -w'`, 30× `ci-kit version`, `scripts/e2e.sh`, `go test -race ./...`, `go test -coverprofile`.

| Measurement | Value |
| --- | --- |
| linux/amd64 stripped binary size | 6648068 bytes |
| `ci-kit version` wall time, median of 30 | 1.78 ms |
| `ci-kit pr-brief` fixture repo | 19 ms |
| `ci-kit jev-lint` deterministic fixture | 18 ms |
| `ci-kit jev-lint` mocked `/v1/systemone` | 19 ms |
| `ci-kit visual-diff` story scoping `--dry-run` | 16 ms |
| `ci-kit visual-diff` identical PNG pair | 13 ms |
| `ci-kit visual-diff` Chrome capture, 1 scoped story | 722 ms |
| `go test -race ./...` | 168 ms, 52 tests, exit 0 |
| statement coverage | 74.1% |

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
