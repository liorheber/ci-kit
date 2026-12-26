# Agents

`ci-kit` is a single Go binary. Prefer `--json`. Do not scrape human output.

## Install

```bash
go install ./cmd/ci-kit
```

## Discover

```bash
ci-kit schema
ci-kit schema visual-diff
ci-kit schema lint
ci-kit schema pr-brief
ci-kit schema ci-doctor
ci-kit schema release
```

## Run

```bash
ci-kit lint --json --offline --explain --base origin/main
ci-kit pr-brief --json --base origin/main
ci-kit release --json --check
ci-kit ci-doctor --json --run https://github.com/OWNER/REPO/actions/runs/123
ci-kit ci-doctor --json --repo OWNER/REPO --history
ci-kit visual-diff --json --dry-run --base origin/main
ci-kit visual-diff --json --base origin/main --base-dir storybook-base --head-dir storybook-head
```

## Exit codes

- `0` pass
- `1` findings, or a visual diff exceeded the threshold
- `2` invalid config or runtime error

`--json` writes one JSON object to stdout and no ANSI. Errors with `--json` write `{"ok":false,"command":"...","error":"..."}` to stderr.

## Config

`ci-kit init` inspects the repo and writes `.ci-kit.yml` with matching presets. `lint` also reads `.github/jev-lint.yml`.

Use `trace[]`, `findings[]` and `decision.skip_reason` to distinguish passes from skipped checks. `jev-lint` is the legacy command. Only enable model checks for authorized diffs. `--provider openai` and `--provider anthropic` support boolean and weighted boolean questions.

`pr-brief` ranks `brief.review_plan[]`. Verify callers and test assertions before running a suggested check. `visual-diff` reports `results[].regions` and `focus_png` for inspection. Both tools use `--ai` for optional advice and priority scoring.

Jev credentials include `TYPESAFE_API_KEY` or `JEV_API_KEY` for TypeSafe and `AI_GATEWAY_API_KEY` for Vercel AI Gateway. No key skips model rules and still runs deterministic checks.

`ci-doctor --ai` sends filtered evidence to available providers. Use `OPENAI_API_KEY` or `ANTHROPIC_API_KEY` for diagnosis, a TypeSafe key for Jev, or `AI_GATEWAY_API_KEY` for both. Only include `--source` when authorized to share source. Preview age cleanup with `--history --retention-days 90` before adding `--remember` to write.

Read `quality.ready` before using release notes. Follow `entries[].sources` to `changes[].evidence`. A preview can succeed with blockers. Only enable `--ai`, `--labels`, `--remember` or `--draft` with authorization. See the [release guide](docs/release.md).

Mine rules deterministic-first from `AGENTS.md` and review history. Use weighted `decision_rules` only for combined judgment calls.

Skill file: [`skills/ci-kit/SKILL.md`](skills/ci-kit/SKILL.md).
