# Review reports

The five review commands produce Markdown overviews without an API key. Run a binary built from this checkout with `go build -o ci-kit ./cmd/ci-kit`. Check `ci-kit schema pr-brief` for `--report-dir` before using a pinned release.

| Command | What to look for |
| --- | --- |
| PR brief | Follow up to three priority changes from a representative importer to a related test. Package imports show dependencies. They cannot prove that a specific function runs. A missing test match can still have shared coverage. |
| Lint | Start with blocking rules and their locations. Check decision scores against thresholds. Coverage distinguishes skipped rules from checks that ran cleanly. |
| Visual diff | Inspect the largest region of the failing target with the most changed pixels. The SVG shows before and after, briefly wipes between them and settles on the pixel mask. Reduced motion keeps the mask visible. The report lists the other targets and full PNG filenames. |
| Release | Verify the comparison range, target, audience and blockers. A ready preview still needs release review. |
| CI Doctor | Trace each of the first three failures from its job to a likely cause and the first check to make. Read the evidence below before acting. History mode shows observed outcomes. |

## Local files

```bash
./ci-kit pr-brief --json --base origin/main --report-dir tmp/reports
./ci-kit lint --json --base origin/main --offline --report-dir tmp/reports
./ci-kit visual-diff --json --base-png before.png --head-png after.png --report-dir tmp/reports
./ci-kit release --json --since HEAD^ --report-dir tmp/reports
./ci-kit ci-doctor --json --log failure.log --report-dir tmp/reports
```

Each run replaces its own `<command>.md`, `<command>.light.svg` and `<command>.dark.svg`. Relative paths start at `--cwd`. Keep the three files together. Open either SVG directly in a browser or preview the Markdown. Visual diff still writes the original images and pixel comparisons under `--output-dir`.

Use `--markdown` for a text-only Markdown review, or `release --report` for the release review. `release --markdown` stays ready to paste as release notes. The export and summary flags work alongside `--json`. Findings still produce reports and retain their usual exit codes. A local write error exits 2.

## GitHub Actions

The source actions accept `report-dir` and append reviews to the job summary. To keep the files after the run, upload the directory with an artifact step that runs even on findings. Share only reports that are safe for readers of the run. Markdown can include file paths, diagnostics and log evidence.

The CLI accepts `--summary` when `GITHUB_STEP_SUMMARY` is set. Existing `--comment` workflows get compact Markdown tables and keep their source links and review details. CI Doctor uses the job summary, including during inline diagnosis. It never uploads log images to a repository branch.

## Inline images

Image publishing is optional. For a trusted same-repository `pull_request` job, use a reviewed revision of the action and binary that include these changes. Grant `pull-requests: write` for the comment and `contents: write` for the image branch. Keep write tokens away from untrusted PR code and builds. Leave publishing off for untrusted jobs, forks and Dependabot.

For example, in a trusted job with both revisions fetched and the reviewed binary already installed, add this step.

```yaml
- name: Review changes
  if: github.event.pull_request.head.repo.full_name == github.repository && github.event.pull_request.user.login != 'dependabot[bot]' && github.actor != 'dependabot[bot]'
  env:
    GITHUB_TOKEN: ${{ github.token }}
    BASE_SHA: ${{ github.event.pull_request.base.sha }}
    HEAD_SHA: ${{ github.event.pull_request.head.sha }}
  run: ci-kit pr-brief --json --base "$BASE_SHA" --head "$HEAD_SHA" --summary --comment --publish-assets
```

The equivalent action input is `publish-assets: "true"` on PR brief, lint, visual diff or release. Keep comments enabled. Release requires `comment: "true"` and a matching `pr`. CLI image publishing requires `--comment` and the exact PR head. A standalone PNG pair has no verified Git revision, so use the local export for that comparison.

The first publication creates a separate `ci-kit-reports` branch. Each command writes two SVGs under `pr/<number>/` and links them by commit SHA. The branch retains past versions in Git history, including file names, rule identifiers and any embedded screenshot crops. A public repository makes these visible to everyone. Disable branch-based deployments for this branch if needed.

If the head does not match, publication is unavailable or the token lacks write access, the overview falls back to Markdown. The `report-images` action output is `published`, `fallback` or empty when disabled. Comment permissions are checked separately. An outdated run skips its comment when the live PR has moved on.
