# License

Check changed dependencies against your [license policy](../../docs/license.md#write-a-policy). Each run adds a job summary and exposes counts to later steps. The default scan stays offline. It needs no GitHub token, model key or write permission.

## Pull requests

[Configure the workflow](https://ci-kit.com/#start/license) or save this example as `.github/workflows/license.yml`. Replace `REVIEWED_COMMIT_SHA` with the full SHA of a reviewed ci-kit revision containing this action. Use Go 1.22.2 or later and Bash on the runner. The action builds the tool from its own checkout. The v0.4.0 binary predates this command.

```yaml
name: Check licenses
on: pull_request
permissions:
  contents: read
jobs:
  license:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@11d5960a326750d5838078e36cf38b85af677262
        with:
          ref: ${{ github.event.pull_request.head.sha }}
          fetch-depth: 0
          persist-credentials: false
      - uses: liorheber/ci-kit/actions/license@REVIEWED_COMMIT_SHA
        id: license
        with:
          version: source
```

The scan compares the **checked-out files** with the PR base commit. Keep the full history. Run a full scan when introducing or changing policy. A clean runner may have lock metadata without license texts. The scanner never downloads packages. Provide reviewed dependency files through your existing trusted build process for better coverage.

The default policy comes from the working tree. For enforcement, protect the workflow and policy. To use the version already approved on the base branch, add this step **before** the license step and set `config: ${{ runner.temp }}/license-policy.yml` under its `with` block.

```yaml
- name: Read approved policy
  env:
    BASE: ${{ github.event.pull_request.base.sha }}
  run: git show "$BASE:.ci-kit.yml" > "$RUNNER_TEMP/license-policy.yml"
```

## Inputs

| Input | Default | Purpose |
| --- | --- | --- |
| `base` | PR base SHA, empty on other events | Compare with a local ref. Use `base: ""` to check all dependencies. |
| `config` | Repository policy | Path to a YAML file with a `license` section. |
| `strict` | `false` | Fail on unresolved review as well as blocked terms. |
| `report-dir` | Empty | Save a Markdown report and light and dark SVGs locally. |
| `notices` | Empty | Create a [notices draft](../../docs/license.md#prepare-a-notices-draft) at a new file path. Requires a full scan. |
| `ai` | `false` | Enable [Jev](../../docs/license.md#ask-jev) only with permission to share license text, context and criteria. |
| `provider` | `auto` | Select `typesafe` or `vercel`. |
| `max-requests` | `50` | Limit model requests per run to 1–500. |
| `typesafe-api-key`, `jev-api-key`, `ai-gateway-api-key` | Empty | Pass a matching Actions secret reference only in a trusted job. |
| `version` | Action ref | Use `source` until a release contains License. |

**Enabling Jev.** Use a separate trusted job with an explicit authorization boundary. Pass only the matching secret, for example `typesafe-api-key: ${{ secrets.TYPESAFE_API_KEY }}` with `ai: "true"` and `provider: typesafe`. The action accepts model calls on push, manual dispatch and same-repository pull requests. Forks, Dependabot PRs, Dependabot actors and other events stay offline. Protect against untrusted workflow changes and keep secrets out of their jobs.

## Results

Check `steps.license.outputs.status` for `passed`, `review` or `blocked`. Counts are available as `checked`, `allowed`, `blocked`, `review`, `warnings` and `decision-requests`. A policy block fails the step. Review stays visible on a successful run unless `strict` or `unknown: fail` makes it fail. Inspect inventory gaps in the summary even when the dependency review count is zero. Use `if: always()` on a follow-up step that needs the outputs after findings. The action never posts a comment or uploads files.
