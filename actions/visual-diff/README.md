# visual-diff

Pull request visual regression. The command:

1. Diffs the pull request against the base branch
2. Maps changed UI files to Storybook stories through the import graph or a glob mapping
3. Serves base and head static builds, or uses URLs you already started
4. Captures screenshots with system Chrome or Chromium
5. Pixel-diffs in pure Go and writes PNG artifacts
6. Optionally upserts a sticky pass/fail comment

`--all` captures every story. `--dry-run` reports the selected stories without launching Chrome.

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
      - uses: liorheber/ci-kit/actions/visual-diff@v0.2.0
        with:
          base-dir: storybook-base
          head-dir: storybook-head
          github-token: ${{ github.token }}
      - uses: actions/upload-artifact@v4
        if: always()
        with:
          name: visual-diff
          path: .visual-diff
```

Chrome or Chromium must be on the runner. GitHub-hosted Ubuntu images already include Google Chrome.

Optional mapping in `.ci-kit.yml`:

```yaml
visual_diff:
  ui_globs: ["**/*.tsx", "**/*.css"]
  stories:
    - files: ["src/ui/Button/**", "src/ui/Button.tsx"]
      ids: ["button--*"]
    - files: ["src/pages/home/**"]
      paths: ["/iframe.html?id=pages-home--default&viewMode=story"]
```
