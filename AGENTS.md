# Agents

`ci-kit` is a single Go binary. Prefer `--json`. Do not scrape human output.

## Install

```bash
go install github.com/liorheber/ci-kit/cmd/ci-kit@latest
```

## Discover

```bash
ci-kit schema
ci-kit schema visual-diff
ci-kit schema jev-lint
ci-kit schema pr-brief
ci-kit schema ci-doctor
```

## Run

```bash
ci-kit jev-lint --json --base origin/main
ci-kit pr-brief --json --base origin/main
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

`ci-kit init` inspects the repo and writes `.ci-kit.yml` with matching presets. `jev-lint` also reads `.github/jev-lint.yml`.

Jev keys: `TYPESAFE_API_KEY` or `JEV_API_KEY` for TypeSafe; `AI_GATEWAY_API_KEY` for Vercel AI Gateway. No key skips model rules and still runs deterministic checks.

Mine rules deterministic-first from `AGENTS.md` and review history. Use weighted `jev_rules` only for combined judgment calls.

Skill file: [`skills/ci-kit/SKILL.md`](skills/ci-kit/SKILL.md).
