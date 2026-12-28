# visual-diff

Compare changed Storybook stories or mapped routes using system Chrome. The report identifies exact pixel shifts, ranks changed regions and names the PNG to inspect. A focus PNG shows base, head and diff side by side.

Read the [CLI guide](../../docs/visual-diff.md) for local PNG comparison, region coordinates, provider settings and failure thresholds.

## Usage

```yaml
name: Visual diff
on:
  pull_request:

permissions:
  contents: read
  pull-requests: write

jobs:
  visual:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4
        with:
          fetch-depth: 0
      - uses: actions/setup-node@v4
        with:
          node-version: 20
          cache: npm
      - run: npm ci
      - run: npm run build-storybook -- --output-dir storybook-head
      - name: Build base Storybook
        run: |
          git worktree add /tmp/base "${{ github.event.pull_request.base.sha }}"
          cd /tmp/base
          npm ci
          npm run build-storybook -- --output-dir "$GITHUB_WORKSPACE/storybook-base"
      - uses: liorheber/ci-kit/actions/visual-diff@v0.5.0
        with:
          base-dir: storybook-base
          head-dir: storybook-head
          output-dir: visual-results
          github-token: ${{ github.token }}
      - uses: actions/upload-artifact@v4
        if: always()
        with:
          name: visual-diff
          path: visual-results/*.png
```

The example appends the report to the workflow summary. The default sticky comment requires pull request write permission. Upload only screenshots safe for readers of the workflow artifacts.

Outputs include `targets`, `failures` and `output-dir`. Set `max-diff-pixels` or `max-diff-ratio` for each target. Use `include-aa: true` to count anti-aliased pixels. The default cap is 40 targets, including with `all: true`.

## Map stories and routes

Map UI files to story IDs or routes in `.ci-kit.yml`.

```yaml
visual_diff:
  ui_globs: ["**/*.tsx", "**/*.css"]
  stories:
    - files: ["src/ui/Button/**", "src/ui/Button.tsx"]
      ids: ["button--*"]
    - files: ["src/pages/home/**"]
      paths: ["/iframe.html?id=pages-home--default&viewMode=story"]
```

## Optional review

Add these inputs under `with` on a trusted workflow to get verification advice and Jev review priority from Vercel AI Gateway.

```yaml
ai: true
llm: vercel
decision-provider: vercel
ai-gateway-api-key: ${{ secrets.AI_GATEWAY_API_KEY }}
```

Alternatively use `llm: openai` with `openai-api-key` or `llm: anthropic` with `anthropic-api-key`. For direct Jev scoring use `decision-provider: typesafe` and `typesafe-api-key`. Both roles support `auto` or `off`, with model overrides via `model` and `decision-model`.

Only bounded [measurements](../../docs/visual-diff.md#optional-review) from failing comparisons go to providers. Advice is optional and cannot change the pixel gate. Keep secrets out of untrusted pull request builds.

[Installation and version pinning](../../README.md#github-actions) · [All commands](../../README.md#commands)

## Review reports

Set `report-dir: tmp/reports` on the source action to save Markdown and both SVG themes. For inline images, [configure trusted publishing](../../docs/reports.md#inline-images) before enabling `publish-assets: "true"`.
