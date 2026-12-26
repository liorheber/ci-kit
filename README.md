# ci-kit

Review a pull request, check repository rules, compare screenshots, prepare release notes and diagnose failed GitHub Actions runs with one executable. All five tools work without a model key.

[Website](https://ci-kit.com) · [Download v0.4.0](https://github.com/liorheber/ci-kit/releases/tag/v0.4.0) · [GitHub Actions](#github-actions) · [Agent guide](skills/ci-kit/SKILL.md) · [Support Lior Heber](https://buymeacoffee.com/liorheber)

## Commands

| Start here | What to inspect | GitHub Action |
| --- | --- | --- |
| [`ci-kit pr-brief`](docs/pr-brief.md) | Review risky changes first. Follow links from a changed line to a caller and an existing test. Try the suggested check. | [PR brief](actions/pr-brief/README.md) |
| [`ci-kit lint`](docs/lint.md) | Find policy violations on a committed diff. See the exact evidence, fix and coverage of each rule. | [Lint](actions/lint/README.md) |
| [`ci-kit visual-diff`](docs/visual-diff.md) | Compare PNGs or affected Storybook stories. Inspect a focused crop and see which elements moved intact. | [Visual diff](actions/visual-diff/README.md) |
| [`ci-kit ci-doctor`](docs/ci-doctor.md) | Trace failed steps to log evidence, related incidents and a recommendation to retry, fix or investigate. | [CI Doctor](actions/ci-doctor/README.md) |
| [`ci-kit release`](docs/release.md) | Review changes since a tag, catch missing migration steps, group related notes and prepare a draft. | [Release](actions/release/README.md) |

## Install

Choose the [release executable](https://github.com/liorheber/ci-kit/releases/tag/v0.4.0) for Linux, macOS or Windows on x64 (`amd64`) or Arm64. Verify its SHA-256 against `checksums.txt`. The following installers handle verification for you.

**Linux and macOS**

```bash
curl -fsSL https://raw.githubusercontent.com/liorheber/ci-kit/v0.4.0/scripts/install.sh -o install-ci-kit.sh
CI_KIT_VERSION=v0.4.0 sh install-ci-kit.sh
```

**Windows PowerShell**

```powershell
Invoke-WebRequest https://raw.githubusercontent.com/liorheber/ci-kit/v0.4.0/scripts/install.ps1 -OutFile install-ci-kit.ps1
.\install-ci-kit.ps1 -Version v0.4.0
& "$HOME\.local\bin\ci-kit.exe" version
```

Add the printed install directory to `PATH` or set `CI_KIT_INSTALL_DIR` before installation. To build locally with Go 1.22.2 or later, run `go install github.com/liorheber/ci-kit/cmd/ci-kit@v0.4.0`. For development in this checkout use `go install ./cmd/ci-kit`.

## Review a branch

Run from a Git repository with both commits available. Replace `origin/main` with your target branch. Commit the changes you want to review.

```bash
ci-kit pr-brief --base origin/main
ci-kit init
ci-kit lint --base origin/main --offline --explain
ci-kit visual-diff --dry-run --base origin/main
```

`ci-kit init` writes a starter `.ci-kit.yml` and GitHub workflow, skipping existing files by default. Start with patterns, forbidden imports, required companion files and size limits from your review history. Use [weighted decision rules](docs/lint.md#write-a-policy) for questions that require judgment. Existing `jev-lint` workflows and policies remain supported. See the [migration guide](docs/lint.md#migration) for credential and JSON changes.

`pr-brief` suggests checks without running them. `visual-diff --dry-run` selects stories without starting a browser. For screenshots, install Chrome or Chromium and provide both builds. Comparing two PNGs needs neither Git nor a browser.

```bash
ci-kit visual-diff --base origin/main --base-dir storybook-base --head-dir storybook-head
ci-kit visual-diff --base-png before.png --head-png after.png --max-diff-ratio 0.001
```

## GitHub Actions

A full release tag such as `@v0.4.0` selects the matching executable. The action verifies its checksum and stops on missing or invalid assets. The job needs Bash (Git Bash on Windows) and no Go setup. Branches, local actions and commit SHAs build the action checkout with Go 1.22.2 or later. To pin a reviewed action SHA and still download a binary, set `with.version` to the release tag. `version: source` forces a build. `version: latest` follows the latest release.

For a read-only lint job, grant `contents: read` and use these steps.

```yaml
- uses: actions/checkout@v4
  with:
    fetch-depth: 0
    persist-credentials: false
- uses: liorheber/ci-kit/actions/lint@v0.4.0
  with:
    offline: "true"
    explain: "true"
    comment: "false"
```

## Optional model providers

| Provider | Credential | Supported roles |
| --- | --- | --- |
| OpenAI | `OPENAI_API_KEY` | Boolean lint decisions, PR and visual advice, failure diagnosis |
| Anthropic | `ANTHROPIC_API_KEY` | Boolean lint decisions, PR and visual advice, failure diagnosis |
| TypeSafe | `TYPESAFE_API_KEY` or `JEV_API_KEY` | Jev decisions and scoring |
| Vercel AI Gateway | `AI_GATEWAY_API_KEY` | Both advice and Jev decisions |

[Lint](docs/lint.md#choose-a-decision-provider) can send changed lines and policy questions when decision rules and a matching key are present. Select OpenAI or Anthropic explicitly. Use `--offline` to prevent model calls. Jev also handles choice and score rules. A compatible endpoint can use `--provider custom`.

[PR brief](docs/pr-brief.md) and [visual diff](docs/visual-diff.md#optional-review) require `--ai`. Choose `--llm` for advice and `--decision-provider` for priority scoring. PR brief shares limited path and change metadata. Visual diff shares measurements without images or paths. Advice cannot change the pass or fail result. Keep credentials out of untrusted workflows.

```bash
ci-kit lint --base origin/main --provider anthropic --explain
ci-kit pr-brief --base origin/main --ai --llm openai --decision-provider typesafe
ci-kit visual-diff --base-png before.png --head-png after.png --ai --llm vercel --decision-provider vercel
```

## Release notes

Run `ci-kit release` from a checkout with full history and tags. It compares the nearest first-parent version tag with HEAD. Use `--since` to name the previous version when HEAD is already tagged.

```bash
ci-kit release --since v0.3.0 --head v0.4.0 --check --json
ci-kit release --since v0.3.0 --audience customers --markdown
ci-kit release --pr 184 --repo OWNER/REPO --report
```

A change titled “Simplify authentication” can shorten sessions from 30 days to 7. The [review report](docs/release.md#fix-a-blocked-release) links to the changed default and flags missing migration guidance. Read `quality.ready` before sharing a preview. Use the [release action](actions/release/README.md) for PR labels, repository memory or a continuously updated draft.

With `--ai`, OpenAI, Anthropic or Vercel can draft audience-specific wording. Jev assesses impact and checks the proposed text against the evidence. GitHub drafts require independently verified model copy or fall back to local wording. [See what gets shared](docs/release.md#optional-writing-and-classification).

## Agents

Read `ci-kit schema` and `ci-kit schema lint` for available commands, flags, defaults, examples, links and report fields. Request `--json` for one object on stdout. Preserve results on exit 1. Exit 0 means pass, 1 indicates findings or a failed run and 2 indicates configuration or runtime errors. JSON errors go to stderr. See the [agent skill](skills/ci-kit/SKILL.md) for suggested fields and permissions.

## CI Doctor

Add a final step to a job with Actions read access for immediate, read-only feedback.

```yaml
- if: failure()
  uses: liorheber/ci-kit/actions/ci-doctor@v0.4.0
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

## Benchmarks

These historical measurements predate v0.3.0.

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

Go 1.22.2 or newer.

## License

MIT. See [LICENSE](LICENSE).
