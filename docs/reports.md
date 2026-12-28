# Review reports

The seven commands below produce Markdown overviews without an API key. [Prove](prove.md#read-a-result) returns replayable comparisons in its own JSON report. Run a binary built from this checkout with `go build -o ci-kit ./cmd/ci-kit`. Check `ci-kit schema pr-brief` for `--report-dir` before using a pinned release.

| Command | What to look for |
| --- | --- |
| PR brief | Start with the highest-risk change. Compare defaults and dependency versions, follow an affected consumer and inspect the suggested test. [Read the JSON evidence](pr-brief.md#agent-contract). |
| Lint | Start with blocking rules and their locations. Check decision scores against thresholds. Coverage distinguishes skipped rules from checks that ran cleanly. |
| [License](license.md) | Trace a blocked version to the policy and its local source. Check unresolved dependencies, inventory gaps and obligations separately. |
| [Test Check](test-check.md) | Read tests that already passed on the old code first. Then read why each remaining test failed there. Tests the old code can’t run stay separate. |
| Visual diff | Inspect the largest region of the failing target with the most changed pixels. The SVG shows before and after, briefly wipes between them and settles on the pixel mask. Reduced motion keeps the mask visible. The report lists the other targets and full PNG filenames. |
| Release | Check the draft against changed options and rollout conditions. Resolve migration blockers before using the note. [Inspect upgrade tasks](release.md#review-the-upgrade-before-publishing). |
| CI Doctor | Trace each of the first three failures from its job to a likely cause and the first check to make. Read the evidence below before acting. History mode shows observed outcomes. |

## Local files

```bash
./ci-kit pr-brief --json --base origin/main --report-dir tmp/reports
./ci-kit lint --json --base origin/main --offline --report-dir tmp/reports
./ci-kit license --json --offline --report-dir tmp/reports
./ci-kit test-check --json --base origin/main --report-dir tmp/reports
./ci-kit visual-diff --json --base-png before.png --head-png after.png --report-dir tmp/reports
./ci-kit release --json --since HEAD^ --report-dir tmp/reports
./ci-kit ci-doctor --json --log failure.log --report-dir tmp/reports
```

Each run replaces its own `<command>.md`, `<command>.light.svg` and `<command>.dark.svg`. Relative paths start at `--cwd`. Keep the three files together. Open either SVG directly in a browser or preview the Markdown. Visual diff still writes the original images and pixel comparisons under `--output-dir`.

Use `--markdown` for a text-only Markdown review, or `release --report` for the release review. `release --markdown` stays ready to paste as release notes. The export and summary flags work alongside `--json`. Findings still produce reports and retain their usual exit codes. A local write error exits 2.

## GitHub Actions

The source actions accept `report-dir` and append reviews to the job summary. To keep the files after the run, upload the directory with an artifact step that runs even on findings. Share only reports that are safe for readers of the run. Markdown can include file paths, diagnostics and log evidence.

The CLI accepts `--summary` when `GITHUB_STEP_SUMMARY` is set. Existing `--comment` workflows get compact Markdown tables and keep their source links and review details. License and Test Check use the job summary without posting PR comments. CI Doctor uses the job summary, including during inline diagnosis. It never uploads log images to a repository branch.

## Inline images

To show a light or dark report in a sticky comment, enable image publishing on GitHub.com. Markdown comments and job summaries work without it. The starter workflows keep image publishing off. Pin a revision that includes the action input and use `version: source` to build the matching binary.

### Add a trusted publishing job

The following example runs independently so a failing build cannot suppress the review. Add the `publish` job under `jobs` in a `pull_request` workflow, or save this whole example as `.github/workflows/review-images.yml`. If another job already posts PR brief comments, disable its comment writes to avoid two jobs updating the same comment. Keep its read-only checks and summaries for every PR.

```yaml
name: Review images
on: pull_request
permissions: {}

jobs:
  publish:
    if: >-
      github.event.pull_request.head.repo.full_name == github.repository &&
      github.event.pull_request.user.login != 'dependabot[bot]' &&
      github.actor != 'dependabot[bot]'
    runs-on: ubuntu-latest
    permissions:
      contents: write
      pull-requests: write
    steps:
      - uses: actions/checkout@11d5960a326750d5838078e36cf38b85af677262
        with:
          ref: ${{ github.event.pull_request.head.sha }}
          fetch-depth: 0
          persist-credentials: false
      - uses: actions/setup-go@40f1582b2485089dde7abd97c1529aa768e1baff
        with:
          go-version: "1.22"
          cache: false
      - uses: liorheber/ci-kit/actions/pr-brief@42a392e55475e978e4aa1ccef777b481e1f868f5
        id: brief
        with:
          version: source
          publish-assets: "true"
      - name: Check image publishing
        env:
          RESULT: ${{ steps.brief.outputs.report-images }}
        run: echo "PR brief images=$RESULT"
```

The built-in `GITHUB_TOKEN` covers both writes. `contents: write` allows publishing the images and `pull-requests: write` allows updating comments. [Permissions apply to the whole job](https://docs.github.com/en/actions/reference/workflows-and-actions/workflow-syntax#permissions). Use this job only if you trust the same-repository branches it accepts. Keep builds of PR code, dependency installation from the PR, tests and Storybook scripts in read-only jobs. The publisher builds ci-kit from the pinned action and reads the PR as data. Leave forks and Dependabot out of the write job.

### Choose reports

| Action | Inputs alongside `publish-assets: "true"` |
| --- | --- |
| PR brief | The action comments by default. Keep the GitHub token enabled. |
| Lint | Keep `comment: "true"`. Use `offline: "true"` to skip model rules. |
| Release | Set `comment: "true"`. The `pr` input defaults to the event's PR number. This previews notes without creating a release. |
| Visual diff | Keep comments enabled and compare builds for the event's PR head. A standalone PNG pair has no verified Git revision, so use local export for that comparison. |

See [ci-kit's workflow](../.github/workflows/pr-checks.yml) for all three text reviews in one publishing job. CI Doctor keeps log evidence local or in the job summary.

### Use the CLI instead

In the same trusted job with a reviewed binary already installed, replace the PR brief action and its status step with this step. A CLI run requires both flags and the exact PR head.

```yaml
- name: Review changes
  env:
    GITHUB_TOKEN: ${{ github.token }}
    BASE_SHA: ${{ github.event.pull_request.base.sha }}
    HEAD_SHA: ${{ github.event.pull_request.head.sha }}
  run: ci-kit pr-brief --json --base "$BASE_SHA" --head "$HEAD_SHA" --summary --comment --publish-assets
```

### Verify the result

Push a commit to a trusted PR and open its updated comment. The image switches with the reader's color scheme. Check the step's `report-images` output if you see a table instead.

| Output | What to check |
| --- | --- |
| `published` | Both SVGs are stored. Follow the comment's image URL to check access. Comment writes have their own permission. |
| `fallback` | The Markdown overview remains available. Check the live PR head, token permissions and branch rules for `ci-kit-reports`. An outdated run skips the comment update. |
| Empty | Check whether the step ran, whether the action and binary support the input, and whether publishing is enabled. |

### Storage and visibility

The first publication creates `ci-kit-reports` if needed. Each command writes two SVGs under `pr/<number>/` and links them by commit SHA. The branch retains past versions in Git history, including file names, rule identifiers and any embedded screenshot crops. A public repository makes these visible to everyone. Exclude the branch from automatic deployments before enabling publication. Removing `publish-assets` switches subsequent comments back to Markdown and leaves existing images in Git history.
