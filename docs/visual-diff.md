# Visual diff

In this repository, [Visual review choice](../.github/workflows/visual-choice.yml) runs on edits to the bot’s review comment. If both boxes are checked, the latest selection wins. An ambiguous double edit resets both. This reconciliation runs from the default branch and may take a few seconds. It only records an advisory choice for the current commit and comparison.

Find the part of a screenshot that changed, see whether it moved intact and verify the result against the original images. The comparison runs locally with no model key.

## Compare two images

```bash
ci-kit visual-diff --base-png before.png --head-png after.png
ci-kit visual-diff --json --base-png before.png --head-png after.png --max-diff-ratio 0.001
```

PNG mode needs neither Git nor Chrome. Relative paths resolve from `--cwd`. Use a separate output directory for each run you want to keep. The default is `.visual-diff`.

1. Open `pair.focus.png` for a change. Its three panels show base, head and diff from left to right around the largest changed region. Large crops are reduced to at most 512×384 per panel. Thin changes remain marked in the diff panel.
2. Open `pair.diff.png` at full size for the other regions. Pink pixels count toward the limit. Yellow pixels were excluded as anti-aliasing. Gray provides context.
3. Check any reported size change first. The comparison aligns top left and pads the smaller dimensions with transparency. If the difference is unexpected, recapture at the same viewport, scale and font settings.

A report such as **Shifted 36 px right · 97.1% of changes · middle left · 165×46 at (36, 152) · 3875 px** means that the foreground in that region matches exactly after translation. Check spacing and alignment there. The detector requires an isolated foreground on the same uniform background, a clear border and equal canvas sizes. It skips ambiguous cases. An absent shift leaves the cause open.

## Compare Storybook builds

```bash
ci-kit visual-diff --json --dry-run --base origin/main --head-dir storybook-head
ci-kit visual-diff --base origin/main --base-dir storybook-base --head-dir storybook-head
ci-kit visual-diff --markdown --base origin/main --storybook-index storybook-head/index.json \
  --base-url http://localhost:6006 --head-url http://localhost:6007
```

Build both revisions first. Capture uses system Chrome or Chromium. Use `--chrome-path` to select the executable. For running URLs, supply the head index locally or map paths in [the workflow example](../actions/visual-diff/README.md#map-stories-and-routes). The import graph and file globs determine scope. Use `--all` to skip change scoping, `--max-stories` to raise the default cap of 40, or `--fallback-url /checkout` to capture a path when nothing matches.

A story missing from the base index is marked `new`. Review its head PNG before accepting a baseline. A capture error requires a fresh comparison. Check that both builds serve the expected route.

## Set a failure policy

- `--threshold` controls color sensitivity per pixel. The default is 0.1. Lower values detect subtler differences. Use `--threshold 0 --include-aa` to count every nonzero measured color difference, including anti-aliased pixels.
- With both allowed limits at zero, any counted change fails. A positive `--max-diff-pixels` or `--max-diff-ratio` activates that limit. When both are positive, exceeding either fails. Equality passes. A ratio of `0.001` allows 0.1%.
- Exit 0 means the gate passed. Exit 1 means a target exceeded a limit or changed UI files had no matching targets. `--fail-on-diff=false` and `--fail-on-no-targets=false` relax the respective gates. Capture errors, bad configuration and runtime errors exit 2.

## Read results in automation

Use `ci-kit schema visual-diff` and `--json`. Keep stdout even on exit 1. For example, after saving the report in `report.json`, extract each failed target's first region and artifact with

```bash
jq '.results[] | select(.status == "fail") | {id, focus_png, diff_png, largest: .regions[0]}' report.json
```

`results` follows `selected` order. `omitted_targets` records matches beyond the cap. Each comparison reports canvas dimensions, optional `size_change`, `ignored_aa_pixels` and `region_count`. A changed target includes `focus_png` and up to five `regions` ranked by counted pixels. Eight-neighbor groups of occupied 8×8 tiles form regions. The bounds use actual changed pixels. Coordinates are zero-based from top left. A positive `shift.dx` means right, a positive `shift.dy` means down. The human report shows the three largest regions. Counts may also include changes outside those shown.

Use `--markdown` for a standalone report or `--summary` to append it to `GITHUB_STEP_SUMMARY` alongside JSON or terminal output. `--comment` updates the sticky PR comment for completed comparisons, including PNG pairs and runs with no matching targets. Dry runs skip comments. See the [GitHub Action](../actions/visual-diff/README.md) for permissions and uploading screenshots.

## Reviewing this repository’s PRs

The [visual review workflow](../.github/workflows/visual-review.yml) compares Storybook and site captures. The comment shows matching close-ups. Open the gallery and select **Slide** to drag the divider across the full screenshots, or use Tab and the arrow keys. **Both**, **Before** and **After** also work when the viewer disables scripts.

The caption describes the largest changed region using its position, measured movement or dominant colors. Color and corner descriptions are estimates from the original PNG pixels, before drawing outlines. A complex image can get just the dimensions and location. Captions require no model and never affect the verdict.

If Chrome times out without other capture errors, the job repeats the affected batch once with a single worker. The first attempt’s JSON stays in the Actions artifact. A second timeout, missing captures or inconsistent results for previously captured views fail the job.

## Optional review

```bash
ci-kit visual-diff --json --base-png before.png --head-png after.png \
  --ai --llm anthropic --decision-provider typesafe
```

Only `--ai` enables model review. It sends measurements from the first eight over-limit targets, each with up to three regions, using one-based target numbers. Screenshots, names, paths, URLs, source and error messages stay outside model requests. A pass, a dry-run selection and a capture error alone trigger no requests.

| Purpose | Providers in automatic selection order | Key |
| --- | --- | --- |
| Review focus and verification | `--llm openai`, `anthropic`, `vercel` | `OPENAI_API_KEY`, `ANTHROPIC_API_KEY`, `AI_GATEWAY_API_KEY` |
| Jev inspection priority | `--decision-provider typesafe`, `vercel` | `TYPESAFE_API_KEY` or `JEV_API_KEY`, then `AI_GATEWAY_API_KEY` |

Use `off` to disable one provider role. Override models with `--model` and `--decision-model`. The optional `analysis` records provider status, review advice and a priority score when available. Scores guide inspection. Only deterministic measurements affect the gate.
