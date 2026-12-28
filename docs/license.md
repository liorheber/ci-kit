# ci-kit license

Check whether a new library fits the way you use and distribute software. Identify the package and version, follow the local license evidence and see which requirement failed. A package can be allowed **and** carry an obligation, such as crediting its author.

[Interactive example](https://ci-kit.com/examples/license) · [GitHub Action](../actions/license/README.md) · [Agent contract](#agent-contract)

## Start offline

Use a [source build](../README.md#install) from this revision. The v0.4.0 binary predates License. Run from the target project root with no model key or setup.

```sh
ci-kit schema license
ci-kit license --offline
ci-kit license --offline --json
```

The default scan reads the **working tree**, including local edits. It never installs dependencies or runs their scripts. Without a policy, expect unapproved entries to need review. Check the coverage before interpreting a clean result. A zero count can mean the project uses an unsupported package manager.

## Write a policy

Add a `license` section to the existing `.ci-kit.yml`. Keep your other checks. Start with the exact identifiers your team has already reviewed. Treat the following examples as fictional team decisions.

```yaml
license:
  allow: [MIT, BSD-3-Clause]
  deny: [UNLICENSED]
  unknown: review
```

Validate locally, then inspect the full inventory.

```sh
ci-kit lint --validate-config --json
ci-kit license --offline --strict
```

Use `--config path/to/policy.yml` on both commands for a separate policy. Export `ci-kit schema config` for editor validation. Identifier matches are exact, including case and spaces. Treat a compound expression as one value. An entry for `MIT` alone does not approve `(MIT OR Apache-2.0)`. An identifier cannot appear in both lists.

### Describe how you ship

Suppose you sell a desktop client. You can include third-party notices in the installer, but cannot distribute your application's source code. Extend your section with one testable requirement per sentence.

```yaml
license:
  context: We sell a closed-source desktop client and bundle libraries in its installer.
  allow: [MIT, BSD-3-Clause]
  deny: [UNLICENSED]
  requirements:
    - Commercial use must be permitted.
    - We must be allowed to redistribute the bundled library.
    - We must be able to keep our application source private.
  obligations:
    attribution: allow
    include_license: warn
    disclose_modifications: deny
  unknown: review
```

**Permissions** describe what you need to do. **Obligations** describe what you are prepared to do in return. For example, `attribution: allow` records a duty to give credit when present. If your policy specifically *requires* licenses to mandate attribution, put “The terms must require attribution” in `requirements`.

| Setting | What happens |
| --- | --- |
| `deny` | An exact match blocks the dependency without a model call. |
| `allow` | A matching identifier preapproves the configured requirements. Reported evidence conflicts still need review. Obligations and extra CLI requirements still apply. |
| `requirements` | Jev evaluates the applicable questions against local license text. A violation blocks the dependency. Unassessed terms need review. |
| `obligations` | Check credit, inclusion of license text or disclosure of modifications. If required, `allow` records it, `warn` adds a warning and `deny` blocks the package. Omit a key to skip that question. |
| `unknown` | `review` keeps uncertainty visible without failing CI. `fail` makes unresolved items and coverage gaps fail CI. `--strict` enables the same behavior for one run. |

Model questions stay unresolved offline, including obligations for preapproved identifiers. Start with the identifier-only policy for a deterministic gate. Use the richer policy when you can review the terms or enable Jev. A warning alone does not fail a strict scan.

## Check a pull request

```sh
git rev-parse --verify 'origin/main^{commit}' &&
  ci-kit license --offline --base origin/main --json
```

Replace `origin/main` with the PR base SHA or actual target branch. Check out the intended head before scanning. The scanner compares the base commit with local files, so uncommitted changes count. It checks dependencies that were added, moved, upgraded or otherwise changed, including changed npm lock entries and tracked license evidence. Removed dependencies drop out. You only need a local install for the version under review.

Inspect `dependencies[].change` for the change kind and previous version or license when known. An `evidence` change can flag edited terms even at the same version. Compare `summary.total` (all discovered dependency locations) with `summary.checked` (selected locations). An empty comparison only says there was nothing in scope. Run **without** `--base` before adopting a policy, after any policy change and before preparing a release. The [read-only action](../actions/license/README.md) can run separately from the starter checks.

### Follow a finding

If a transitive package is blocked, start with `manifest`, `path` and `via`. Verify which direct dependency introduced the version. Compare its `source` with the files that actually ship. Check the cited passage in context, including any exceptions. A newer parent release may remove the dependency. Update the lockfile through your normal review process, then rerun the same check. Do not add an approval simply to clear CI.

## Ask Jev

Only enable `--ai` with permission to share **license text, product context and policy questions**. License text can contain names, contact details and proprietary terms. The scanner sends passages from the local license and the applicable questions. It does not send a repository diff or the dependency inventory. Model requests can incur charges.

```sh
ci-kit license --ai --provider typesafe --max-requests 10 --json
```

For a one-off question, override `context` and repeat `--require` without editing the policy. These extra requirements apply even to preapproved identifiers.

```sh
ci-kit license --ai --provider vercel \
  --context 'We ship an offline mobile app.' \
  --require 'Commercial use must be permitted.' \
  --require 'We must be able to redistribute the library in the app.' --json
```

- `--provider auto` prefers TypeSafe (`TYPESAFE_API_KEY` or `JEV_API_KEY`) then Vercel AI Gateway (`AI_GATEWAY_API_KEY`). Choose a provider explicitly to restrict where terms go. Keep keys out of the policy.
- The limit is 16 requirements of up to 512 characters each and 2,048 characters of context. Each decision uses at most 32 KiB of license text. Oversized text goes to review instead of being silently truncated.
- Use `--offline` with the same policy to see `decision.planned`, the distinct request count before limits. Identical text with the same questions reuses an answer within the run. The default budget is 50 requests. Set `--max-requests` from 1 to 500. Requests stop on a provider error or after five minutes. A missing key, provider failure or exhausted budget leaves affected questions unresolved.
- Jev chooses from a fixed set of answers. Confidence below 0.80 means uncertainty. When available, the cited excerpt comes from the local file. The excerpt shows up to 480 characters from the beginning of a selected passage. Confirm the wording at the reported line before relying on a result. Model confidence is not a legal determination.

## Coverage and limits

| Source | Included | Check manually |
| --- | --- | --- |
| Go | `go.mod` requirements including explicit `// indirect` entries. Looks for evidence under `vendor` or in the local module cache. | Replacements, workspace overrides in `go.work`, unlisted transitive modules and build-specific version selection. The scanner does not resolve a module graph from `go.sum`. |
| npm | `package-lock.json` v2/v3 entries including nested, hoisted, dev and optional packages. Uses local `node_modules` files when available. | Linked workspaces, stale installations and lockfile gaps. Without a usable lockfile, the installed graph starting at `package.json` stays in scope and coverage is incomplete. |

A declared npm identifier can support an exact policy match without installed files. Jev needs actual terms. ci-kit checks common `LICENSE`, `LICENCE` and `COPYING` filenames and collects `NOTICE` separately. It recognizes a limited set of MIT, BSD-3-Clause and Apache-2.0 text variants. An installed text that fails to match the expected form for one of these identifiers can prevent automatic approval. Multiple license files require manual review. Inspect custom terms, extra files and exceptions directly. No license scanner can establish that every shipped artifact was included from manifest data alone.

Nested projects are scanned. In Git, tracked and nonignored untracked manifests count. Dependency directories supply evidence only. Discovery skips `.git`, `dist`, `.next` and `coverage`. Narrow large scans with `--cwd` and supply the intended policy with `--config`. Limits include 256 manifests, 5,000 dependency locations, 16 MiB per lock or Go manifest, 1 MiB per `package.json`, 128 KiB per evidence file and 64 MiB of scan data.

## Prepare a notices draft

```sh
ci-kit license --offline --notices THIRD_PARTY_NOTICES.md --json
```

Choose a new file path. The command requires a full scan and refuses to overwrite an existing file. It copies available local license and notice text, including for blocked packages. Check `notices.included`, `notices.missing` and `gaps[]` even on exit 0. Review the draft against the actual distribution, including credits, license texts, notices and any missing evidence. Keep it private until checked. A generated draft does not prove that obligations are satisfied.

## Agent contract

Read `ci-kit schema license` before parsing. Use `--json` for the complete inventory and preserve stdout on exit 1. For example, save a private report in a fresh temporary file and select issues with `jq`.

```sh
(
report=$(mktemp) || exit 2
code=0
ci-kit license --offline --json > "$report" || code=$?
if [ "$code" -lt 2 ]; then
  jq '{status, strict, summary, gaps, decision,
       issues: [.dependencies[] | select(.status != "allowed" or (.warnings | length) > 0)
         | {name, version, manifest, via, source, reasons, checks, warnings}]}' "$report"
fi
rm -f "$report"
exit "$code"
)
```

| Field | How to interpret it |
| --- | --- |
| `status`, `ok`, `strict` | `blocked` takes precedence over `review`. A review may succeed. `ok` reflects the exit decision. |
| `manifests[]`, `gaps[]` | Confirm expected project coverage even when no packages are listed for review. |
| `dependencies[]` | One result per selected location. Inspect `status`, `reasons[]`, `issue`, `obligations[]` and `warnings[]`. |
| `checks[]` within each result | A requirement can be `satisfied`, `violated` or `uncertain`. Obligations use `required`, `not_required` or `uncertain`. Look for `confidence`, `line` and `evidence` when available. |
| `decision` | Inspect `requests`, `reused`, `errors` and `skip_reason` for partial or skipped model work. |

Exit 0 means no blocking findings. Exit 1 means a block or a review that fails policy. Exit 2 means invalid input or a runtime error, with JSON errors on stderr. Use `--markdown` for a readable review, `--summary` for GitHub Actions or [`--report-dir`](reports.md) for local Markdown and SVG previews.
