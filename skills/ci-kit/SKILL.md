---
name: ci-kit
description: Run ci-kit visual-diff, jev-lint, and pr-brief with --json. Use when reviewing a pull request, checking visual regressions scoped to changed stories, linting changed lines, or writing a Why/How brief.
---

# ci-kit

Install: `go install github.com/liorheber/ci-kit/cmd/ci-kit@latest`

Always pass `--json`. Read `ci-kit schema <command>` before parsing.

1. `ci-kit pr-brief --json --base origin/main` for Why / How, blast radius, and risk zones.
2. `ci-kit jev-lint --json --base origin/main` for changed-line findings. Exit 1 means findings.
3. `ci-kit visual-diff --json --dry-run --base origin/main` to see which stories the diff touches. Capture only when Storybook dirs or URLs exist.

Exit codes: 0 pass, 1 findings, 2 error.
