<img align="right" src="docs/images/kit.png" width="100" height="100" alt="Kit, the ci-kit fox">

# ci-kit

Catch visual regressions, check whether new tests fail on the old code, and diagnose CI failures. Run ci-kit locally or in GitHub Actions without an API key.

**Install on macOS or Linux** · [Windows and other options](#install)

```sh
curl -fsSL https://raw.githubusercontent.com/liorheber/ci-kit/main/scripts/install.sh | sh
```

**Should you retry a failed job?** In our [November 2026 GitHub Actions sample](https://www.ci-kit.com/data#2026-11), 659 runs failed on the first attempt. Only 58 were retried and 46 of those later passed. Before you rerun anything, check the failed step. [Try the npm 503 example](https://www.ci-kit.com/examples/ci-doctor) in your browser or pipe the same sample log into CI Doctor offline.

```sh
printf '%s\n' 'npm error code E503' 'npm error 503 Service Unavailable - GET https://registry.npmjs.org/ms' | ci-kit ci-doctor --log - --json
```

Expect `decision: rerun` and `action: none`. The command exits with status 1 because the sample job failed. Wait for npm to recover and check that the job is safe to repeat. [Add a read-only diagnosis to your workflow](https://www.ci-kit.com/docs/ci-doctor#diagnose-one-job).

**Visual review on [PR #67](https://github.com/liorheber/ci-kit/pull/67#issuecomment-8147917857)** · Adding Test Check made the mobile toolbar wrap from one row to two.

[![Excerpt from ci-kit’s PR comment showing 53,753 changed pixels on the mobile homepage. The seven tools in one row become two rows of four.](docs/images/visual-review.png)](https://github.com/liorheber/ci-kit/pull/67#issuecomment-8147917857)

[Website](https://www.ci-kit.com) · [Learn](https://www.ci-kit.com/learn) · [CI statistics](https://www.ci-kit.com/data) · [Compatibility](https://www.ci-kit.com/learn/compatibility) · [Download v0.6.1](https://github.com/liorheber/ci-kit/releases/tag/v0.6.1) · [GitHub Actions](#github-actions) · [Agent setup](AGENTS.md) · [☕ Buy me a coffee](https://buymeacoffee.com/liorheber)

## Add PR checks in one paste

Copy [**ci-kit.yml**](internal/initcmd/templates/ci-kit.yml) into `.github/workflows/ci-kit.yml` and open a pull request. That's the entire setup. PR Brief prioritizes the review, Lint checks changed lines and Release previews notes without publishing. If a job fails, CI Doctor adds a diagnosis to its summary. The workflow uses a temporary policy until you add your own. No local installation, build command or API key is required.

**Want model review?** Paste [**ci-kit-ai.yml**](internal/initcmd/templates/ci-kit-ai.yml) at the **same path** instead. Use this version only if trusted same-repository PRs may share changed lines, questions and review metadata with the [providers below](#optional-model-providers). PR Brief and Lint use matching Actions secrets. Release and CI Doctor stay local. Adding a key later needs no workflow edit. Fork and Dependabot PRs get local checks without model keys or comments.

**Prefer a policy tailored to your repo?** Use [ci-kit v0.6.1](#install) to generate this workflow, preview setup and select AI. In the target repository, run

```sh
ci-kit init
```

Commit the generated files. Use `ci-kit init --ai` for the model-enabled workflow. The installer finds nested Go, JavaScript, TypeScript and migration projects and adds security and workflow checks. See [what it detected](#preview-and-customize) before writing anything.

**Working with an agent?** Give it [AGENTS.md](AGENTS.md) and paste this request.

> Set up ci-kit for this repo. Preview the plan, preserve our existing checks, add offline PR checks and verify them on a committed diff. Suggest up to three improvements based on actual files. Allow sticky PR comments on trusted branches. Leave model calls, release publishing and automatic repairs off.

## Commands

| Start here | What to inspect | GitHub Actions |
| --- | --- | --- |
| [`ci-kit pr-brief`](docs/pr-brief.md) | Review risky changes first. Follow links from a changed line to a caller and an existing test. Try the suggested check. | [PR brief](actions/pr-brief/README.md) |
| [`ci-kit lint`](docs/lint.md) | Find policy violations on a committed diff. See the exact evidence, fix and coverage of each rule. | [Lint](actions/lint/README.md) |
| [`ci-kit license`](docs/license.md) | Check Go and npm dependencies for terms that conflict with your product. Trace blocked packages and review attribution requirements. | [License](actions/license/README.md) |
| [`ci-kit prove`](docs/prove.md) | Compare a call on two commits. Inspect the input, both results and the command that replays the change. | [Prove](actions/prove/README.md) |
| [`ci-kit test-check`](docs/test-check.md) | Run a change’s new tests on the old code. Find tests that already passed before it and tests that flake. | [Test Check](actions/test-check/README.md) |
| [`ci-kit visual-diff`](docs/visual-diff.md) | Compare PNGs or affected Storybook stories. Inspect a focused crop and see which elements moved intact. | [Visual diff](actions/visual-diff/README.md) |
| [`ci-kit ci-doctor`](docs/ci-doctor.md) | Trace failed steps to log evidence, related incidents and a recommendation to retry, fix or investigate. | [CI Doctor](actions/ci-doctor/README.md) |
| [`ci-kit release`](docs/release.md) | Review changes since a tag, catch missing migration steps, group related notes and prepare a draft. | [Release](actions/release/README.md) |

## Install

v0.6.1 has every tool, including Test Check. It also supports setup previews and offline policy validation.

Choose the [release executable](https://github.com/liorheber/ci-kit/releases/tag/v0.6.1) for Linux, macOS or Windows on x64 (`amd64`) or Arm64. Verify its SHA-256 against `checksums.txt`. The following installers handle verification for you.

**Linux and macOS** · The [installer](scripts/install.sh) at the top of this page downloads the latest release. To pin both the installer and the binary to v0.6.1, run

```bash
curl -fsSL https://raw.githubusercontent.com/liorheber/ci-kit/v0.6.1/scripts/install.sh | CI_KIT_VERSION=v0.6.1 sh
```

**Windows PowerShell**

```powershell
Invoke-WebRequest https://raw.githubusercontent.com/liorheber/ci-kit/v0.6.1/scripts/install.ps1 -OutFile install-ci-kit.ps1
.\install-ci-kit.ps1 -Version v0.6.1
& "$HOME\.local\bin\ci-kit.exe" version
```

Add the printed install directory to `PATH` or set `CI_KIT_INSTALL_DIR` before installation. To build locally with Go 1.22.2 or later, run `go install github.com/liorheber/ci-kit/cmd/ci-kit@v0.6.1`. For development in this checkout use `go install ./cmd/ci-kit`.

## Review a branch

Run from a Git repository with both commits available. Replace `origin/main` with your target branch. Commit the changes you want to review.

```bash
ci-kit pr-brief --base origin/main
ci-kit lint --base origin/main --offline --explain
ci-kit visual-diff --dry-run --base origin/main
```

`pr-brief` suggests checks without running them. `visual-diff --dry-run` selects stories without starting a browser. For screenshots, install Chrome or Chromium and provide both builds. Comparing two PNGs needs neither Git nor a browser.

```bash
ci-kit visual-diff --base origin/main --base-dir storybook-base --head-dir storybook-head
ci-kit visual-diff --base-png before.png --head-png after.png --max-diff-ratio 0.001
```

## Check dependency licenses

[Try the example](https://www.ci-kit.com/examples/license) or use [ci-kit v0.6.1](#install) to scan the working tree. The first run needs no configuration, network or model key.

```sh
ci-kit license --offline
ci-kit license --offline --base origin/main --json
```

Start with [identifiers your team has reviewed](docs/license.md#write-a-policy). Add plain-language criteria for unfamiliar terms. For example, a team that ships a desktop app might add this section to `.ci-kit.yml`.

```yaml
license:
  context: We sell a desktop app and bundle libraries with the installer.
  allow: [MIT]
  deny: [UNLICENSED]
  requirements:
    - Commercial use must be permitted.
    - We must be able to distribute the bundled library.
```

Exact denials block the check. Unresolved terms stay visible as **review**. Use `--strict` to fail on them too. With permission, [ask Jev](docs/license.md#ask-jev) to check local license text against the criteria. Track obligations such as attribution separately and [prepare a notices draft](docs/license.md#prepare-a-notices-draft) for review. The [License action](actions/license/README.md) runs independently of the starter workflows.

## Compare behavior with Prove

[Try the checkout example](https://www.ci-kit.com/examples/prove). A test expects `price(20)` to return $20. The PR returns $18. Should guests get the discount too?

Use [ci-kit v0.6.1](#install) to preview the edited lines and available workloads. The preview runs no project code.

```sh
ci-kit prove --dry-run --base origin/main --head HEAD --json
```

To compare calls, [prepare a local runtime image](scripts/prove-runtime/README.md) on a disposable runner without secrets. Prove supports Python, JavaScript, TypeScript, Go and [a subset of Java](docs/prove.md#runtime-coverage).

```sh
image=$(docker image inspect --format '{{.Id}}' ci-kit-runtime:local) &&
  ci-kit prove --sandbox "$image" --base origin/main --head HEAD --json > prove.json
```

Inspect `changes[].replay` to repeat a difference offline. Check `coverage[]` and `skipped[]` for calls Prove couldn't verify. A confirmed difference exits `1`. Keep the report private.

- [Choose inputs](docs/prove.md#choose-a-run) with `--record` for a base workload, `--chosen` for reviewed calls or `--proposals` for an agent’s suggestions.
- [Protect a result in CI](https://www.ci-kit.com/#start/prove). Save a call with `--save-contract review.jsonl`. Review the expected result and commit it to `.ci/prove.jsonl` on the base branch. The [Prove action](actions/prove/README.md) fails if a required call changes or cannot be verified.
- [Measure discovery coverage](scripts/prove-shadow/README.md) before requiring it. The starter workflows leave Prove off.

## Check that new tests can fail

[Try the example](https://www.ci-kit.com/examples/test-check). A PR discounts orders of $20 or more and adds two tests. One of them would have passed without the change.

```sh
ci-kit test-check --dry-run
ci-kit test-check --base origin/main
```

Test Check needs v0.6.0 or later. It finds the added and edited Go, Vitest, Jest, `node:test` and pytest tests, then runs them on the code from before the change. They should fail there and pass every time on the new code. Both commits go into temporary folders, so your checkout stays as it is.

A test that already passed gets a warning. A test the old code can’t run is listed separately and never counts as proof. Keep a deliberate one with a reason in the test, such as `// test-check: allow Small orders must keep their price.`

This runs project code, so use it where you run your tests. Findings don’t fail the job until you add `--strict`. [Read the guide](docs/test-check.md) or add the [read-only Action](actions/test-check/README.md).

## Review reports

PR Brief, Lint, License, Test Check, Visual Diff, Release and CI Doctor can save a Markdown review with light and dark SVGs. Use v0.5.0 or later for these flags.

```bash
ci-kit pr-brief --json --base origin/main --report-dir tmp/reports
ci-kit lint --json --offline --base origin/main --report-dir tmp/reports
ci-kit license --json --offline --report-dir tmp/reports
```

Open `tmp/reports/pr-brief.md` to follow imports from affected files to related tests. Use `--summary` for a GitHub Actions job summary. PR comments include a Markdown overview by default.

**Want inline images in PR comments?** Follow the [copyable publishing job](docs/reports.md#inline-images). Use `publish-assets: "true"` on a pinned source action or `--comment --publish-assets` with the CLI. Grant `contents: write` and `pull-requests: write` only to a trusted publishing job. ci-kit stores light and dark images on `ci-kit-reports` and falls back to Markdown if it cannot publish.

## Preview and customize

```bash
ci-kit init --dry-run --json
```

Read `files[].action` for **create**, **keep** or **replace**. Each `preview` shows the proposed template, including for files marked **keep**. The command never returns the existing file body. Check `detected` for evidence and `suggestions` for optional next steps such as Storybook scoping or a failure watchdog.

- Repeating setup succeeds without rewriting files. Existing policy aliases such as `.github/jev-lint.yml` stay active. If a PR workflow already runs lint or PR brief, merge missing steps there. Detection covers direct actions and common CLI calls. Check custom wrappers yourself.
- `init --ai` can upgrade an unchanged offline PR template. Plain `init` preserves an existing AI workflow. Switch the stock workflow back with `init --offline`. Both modes leave customized workflows alone. Passing `--force` replaces the standard files, including your custom `.ci-kit.yml`. Preview with `--force --dry-run --json` first.
- Keep configuration small. This entire policy enables Go checks and security rules, with one line-count exception.

```yaml
presets: [go, security]
disable: [go-max-file-lines]
```

The [v0.6.1 release](docs/lint.md#validate-the-policy) supports `ignore: [node_modules, dist]` across lint and [file types and path filters](docs/lint.md#choose-checks-from-changed-files) on every rule. Validate the policy offline with `ci-kit lint --validate-config --json`. Export the editor schema with `ci-kit schema config`. Upgrade older workflows before relying on filters for model requests.

Use [local checks and decision rules](docs/lint.md#write-a-policy) for team conventions. Check `ci-kit lint --offline --explain` on a committed diff. Existing `jev-lint` workflows and policies remain supported. See the [migration guide](docs/lint.md#migration).

## GitHub Actions

A full release tag such as `@v0.6.1` selects the matching executable. The action verifies its checksum and stops on missing or invalid assets. The job needs Bash (Git Bash on Windows) and no Go setup. Branches, local actions and commit SHAs build the action checkout with Go 1.22.2 or later. To pin a reviewed action SHA and still download a binary, set `with.version` to the release tag. `version: source` forces a build. `version: latest` follows the latest release.

Use lowercase `"true"` or `"false"` for boolean inputs. For example, the visual diff action rejects `fail-on-diff: "True"` with exit code 2 so a typo cannot silently disable the check. The lint, legacy jev-lint, PR brief and visual diff actions use the pull request’s head SHA when available. Set `head` to compare a specific commit instead.

The lint, PR brief, visual diff, release and CI Doctor actions add a job summary when GitHub provides `GITHUB_STEP_SUMMARY` and the selected binary supports `--summary`. This also works with pinned releases.

The [offline workflow](internal/initcmd/templates/ci-kit.yml) and [AI workflow](internal/initcmd/templates/ci-kit-ai.yml) pin action commits and the binary version. Each workflow runs two jobs with full history. The independent release preview uses `contents: read` and `pull-requests: read` so a lint failure cannot skip it. Both jobs use `actions: read` for the final CI Doctor step on failure. Same-repository reviews use `pull-requests: write` for sticky comments. For a read-only job, remove that permission, set PR brief’s `github-token: ""` and lint’s `comment: "false"`.

## Optional model providers

Add a repository secret under **Settings → Secrets and variables → Actions** if you need one. The AI workflow passes only the names below through explicit action inputs. You never put a key in YAML. GitHub resolves them on each run. `ci-kit init --ai --dry-run --json` shows provider names for **local** environment variables in `local_providers`. It has no access to GitHub secret values.

| Provider | Credential | Supported roles |
| --- | --- | --- |
| OpenAI | `OPENAI_API_KEY` | Boolean lint decisions, PR and visual advice, failure diagnosis |
| Anthropic | `ANTHROPIC_API_KEY` | Boolean lint decisions, PR and visual advice, failure diagnosis |
| TypeSafe | `TYPESAFE_API_KEY` or `JEV_API_KEY` | Jev decisions and scoring |
| Vercel AI Gateway | `AI_GATEWAY_API_KEY` | Both advice and Jev decisions |

[Lint](docs/lint.md#choose-a-decision-provider) can send changed lines and policy questions when decision rules and a matching key are present. With `--provider auto` or the AI workflow, lint picks the first available key in this order — Gateway, TypeSafe, Jev alias, OpenAI, Anthropic. Plain CLI lint keeps its previous Gateway and TypeSafe discovery. Automatic advice prefers OpenAI, Anthropic, then Gateway. Priority scoring prefers TypeSafe or Jev, then Gateway. Different roles can use different providers. Missing keys skip those roles. Use `--offline` to prevent model calls. Jev also handles choice and score rules. A compatible endpoint can use `--provider custom`.

[PR brief](docs/pr-brief.md) and [visual diff](docs/visual-diff.md#optional-review) require `--ai`. Choose `--llm` for advice and `--decision-provider` for priority scoring. PR brief shares limited path and change metadata. Visual diff shares measurements without images or paths. Advice cannot change the pass or fail result. Keep credentials out of untrusted workflows.

```bash
ci-kit lint --base origin/main --provider auto --explain
ci-kit pr-brief --base origin/main --ai --llm openai --decision-provider typesafe
ci-kit visual-diff --base-png before.png --head-png after.png --ai --llm vercel --decision-provider vercel
```

[License](docs/license.md#ask-jev) uses Jev through TypeSafe or Vercel only with `--ai`. Get permission to share license text, context and policy questions first. A reported violation can block CI. Confirm it against the cited terms.

[Prove](docs/prove.md#model-selected-inputs) runs offline by default. Its separate `--ai` option shares edited source excerpts, paths and coverage and runs model-selected inputs. Use it only with permission for both steps. With [`--ai --agent fx`](docs/prove.md#investigate-with-fx), Vercel fx can inspect callers and refine inputs after each comparison. Optional [Jev review](docs/prove.md#rank-changes-with-jev) scores observed changes separately. Replay works offline.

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

Start with the [agent setup playbook](AGENTS.md). Read `ci-kit schema` and `ci-kit schema lint` for available commands, flags, defaults, examples, links and report fields. Request `--json` for one object on stdout. Preserve results on exit 1. Exit 0 means pass, 1 indicates findings or a failed run and 2 indicates configuration or runtime errors. JSON errors go to stderr. For [Prove](docs/prove.md#read-a-result), also check stdout on exit 2 for incomplete comparisons. See the [agent skill](skills/ci-kit/SKILL.md) for suggested fields and permissions.

## CI Doctor

Add a final step to a job with Actions read access for immediate, read-only feedback.

```yaml
- if: failure()
  uses: liorheber/ci-kit/actions/ci-doctor@v0.6.1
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

## How this repository uses ci-kit

Compare visual changes side by side, see lint findings inline and preview release notes. Open the Artifacts tab on the PR for details, or review in comments if the tab is unavailable.

The [PR checks workflow](.github/workflows/pr-checks.yml) tests the proposed binary with read-only permissions for release impact, a PR brief and [repository lint](.ci-kit.yml). On trusted PRs, a separate job runs pinned actions to update each comment with a light or dark SVG. The `ci-kit-reports` branch keeps the images and a `site/vercel.json` that disables deployments for that branch. Lint posts review threads on the exact added lines. Its status comment keeps the verdict and any findings that apply across files. Release previews the note and flags missing guidance without creating a release. Go and JavaScript/TypeScript checks [follow the changed files](docs/lint.md#choose-checks-from-changed-files). Trusted same-repository PRs use one Amazon Ergo 1.0 request through AI Gateway for [review advice](docs/pr-brief.md#optional-model-review) when the key is available. The brief sends filtered metadata only. Lint separately uses the bounded diff for matching model questions. Fork and Dependabot reviews run without model keys or comment writes.

[Visual review](.github/workflows/visual-review.yml) compares [Storybook stories](site/src/Tools.stories.tsx) for all seven demos and the setup form at desktop size. It also compares the homepage and two docs pages at desktop and phone sizes. New stories get a first screenshot. Subsequent PRs compare against the merge base. On trusted PRs, a single comment reports no visual changes in one line or shows aligned **Before** and **After** close-ups. Expand the full screenshots for context. First captures are grouped in a collapsed gallery. Pink outlines identify the largest changed regions on both images. A separate job publishes the review PNGs to the public `ci-kit-visuals` branch on GitHub. Each snapshot includes a `site/vercel.json` that disables automatic deployments for that branch. Identical screenshots reuse the latest snapshot. Those images remain in Git history. Originals and JSON stay in the seven-day `visual-review` artifact. Use **Approve visuals** or **Request visual changes** in the comment to record a decision. These checkboxes are advisory. When you switch choices, a workflow clears the earlier tick. An ambiguous double selection clears both. A new commit or a different comparison resets them. Forks and Dependabot get the read-only Actions summary and artifact. Build errors and blank captures fail the job.

**PR artifacts and fallback.** On trusted PRs in this repository, both workflows try to attach [GitHub PR artifacts](https://docs.github.com/en/pull-requests/reference/pull-request-artifacts) to the reviewed commit. Open a comment’s report link for the ranked review targets, lint coverage, release notes and sources, or an interactive gallery of changed and new views. The gallery embeds the existing review PNGs. No gallery is needed for a clean comparison.

Reviewers without preview access can still use the comments, inline findings, images and checkboxes. Each report falls back independently when the upload is unavailable, rejected, too large or times out. A failed upload never changes the check verdict. Set the Actions repository variable `CI_KIT_PR_ARTIFACTS` to `off` to disable PR artifacts. This leaves inline images enabled. Remove the variable to restore automatic artifact publishing. In custom workflows using this source revision, set `CI_KIT_PR_ARTIFACTS: auto` alongside the trusted `--comment` step and pass the PR head SHA. The same `pull-requests: write` permission covers both.

Run Storybook with Node 24 from the repository root.

```bash
npm ci --prefix site
npm run storybook --prefix site
```

To preview target selection after committing a change, run `npm run build-storybook --prefix site` and then `./ci-kit visual-diff --json --dry-run --base origin/main --head-dir site/storybook-static` with a local build of ci-kit.

[CI Doctor](.github/workflows/ci-doctor.yml) diagnoses the exact failed or timed-out attempt in a read-only job summary, even when someone has already started a retry.

## Develop

```bash
go test -race ./...
go vet ./...
go build -o ci-kit ./cmd/ci-kit
./scripts/e2e.sh
```

Go 1.22.2 or newer.

Run `./scripts/review-eval.sh` with Go and Node.js 24 to replay the PR review cases offline. These fixtures cover incomplete evidence, duplicate and stale comments, missing tests, safe release wording, visual changes and retries. CI runs the Go cases in the race suite and the Node tests in Visual review.

## License

MIT. See [LICENSE](LICENSE).
