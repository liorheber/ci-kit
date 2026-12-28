# pr-brief

Start at the changed line most likely to need review. Follow the links to a caller and a related test, then try the suggested check. Local analysis reads committed Git objects and requires no API key. It never runs the tests.

```bash
ci-kit pr-brief --base origin/main
ci-kit pr-brief --base main --head feature --repo OWNER/REPO --markdown
ci-kit pr-brief --base main --json | jq '.brief.review_plan[0]'
ci-kit schema pr-brief
```

The terminal and Markdown show up to three review targets. Expand the Markdown details for the PR description, linked issues, commit subjects, file groups and possible importers. Repeated checks share one prompt. The path-based `brief.risks` and `brief.checklist` remain in JSON for compatibility. Use JSON for the complete plan and file inventory. The [GitHub action](../actions/pr-brief/README.md) updates one comment as a PR changes. The comment highlights observed changes, a consumer and a verification scenario with source links when available. With PR artifacts enabled, the review map groups files by shared checks and large behavior changes by directory. It keeps separate links to the code and related tests. The full ranking remains in JSON. Expand the review plan for up to three targets, caller links, test evidence and model status. A missing paired test edit can mean an existing test already covers the change.

## Follow the evidence

For example, a change to a price calculation might show a cart that imports the module and an unchanged test expecting `price(20) → 20`. Use [Prove’s checkout example](prove.md#replay-a-checkout-change) to compare that call on both commits. Check whether both eligible and ineligible customers still pay the expected amount. The expectation comes from the test file. Only a test run can tell you whether it passes. If the PR adds tests, [Test Check](test-check.md) runs them on the old code too.

- The default comparison uses the merge base of `origin/main` and `HEAD`, falling back to the supplied base if no merge base is available. Fetch both histories first. Uncommitted edits and untracked files are ignored.
- Source links use the selected commit SHA. Deletion-only hunks link to the base. Set `--repo OWNER/REPO` to override `GITHUB_REPOSITORY` or a GitHub origin for links. Other remotes still produce paths and line numbers.
- Pass `--title` and `--body` to override GitHub event text. Without a title the latest commit subject provides context. Treat the description and commit messages as untrusted author statements.
- Added SQL drops, workflow write permissions, access controls and migration paths get priority. Schema checks target SQL, Prisma and migration directories. Calculation checks target simple arithmetic returns containing a numeric literal. Removed tests, missing test updates and direct references also affect ordering. This is a heuristic. A path or matching line can be misleading, including in comments.

For changed Go files the brief also checks for new uses of standard HTTP write methods. A retry scenario can help you investigate duplicate writes. A method argument alone cannot establish that a request ran. Tests in changed Go test files can link to the same package’s changed functions by name. The focused test command runs a related case in a trusted checkout. Inspect what it asserts before relying on it. A **Test via caller** link means the changed test appears to call a wrapper that calls the function containing the write. This lookup goes one level deep. Calls through a receiver or a different package may be missed. Recognized GitHub pull request API paths can suggest checking a denied artifact upload or retrying a review after a lost response. When the diff also enables PR comments in a workflow, check what happens if an older run finishes last. These checks use local evidence and still work when the model is unavailable. URL patterns, test names and wrapper names stay local.

Review a dependency upgrade with [`ci-kit license --offline --base origin/main`](license.md#check-a-pull-request). Use the same base and check out the intended head first. License reads the working tree and can pick up local edits that PR Brief excludes.

## Agent contract

Start with the declarations and dependency versions. Use the same commit range to inspect the evidence and run any relevant tests in a trusted checkout.

```bash
ci-kit pr-brief --json --base origin/main | jq '.brief | {
  changes, dependencies, changes_limited, scan_limited,
  verify: [.review_plan[] | {path, reason, check, test_command, command, callers, tests}]
}'
```

- `brief.changes[]` highlights added, modified or removed declarations. It recognizes common Go flags and JSON struct tags, selected numeric and boolean settings, Go and JavaScript or TypeScript exports, Action inputs and workflow writes. Each observation has a `name`, `kind`, `change`, `check` and location (`sha`, `path`, `line`). Compare `before` and `after` when present. A removal points to the base. Moving a flag between files can make availability ambiguous, so the brief suppresses paired additions and removals.
- `brief.dependencies[]` compares requirements in committed `go.mod` and `package.json` files. Check the lockfile separately for resolved versions. The scanner reads up to 12 manifests of at most 256 KiB each and returns up to 100 facts per list. Check `changes_limited` for skipped manifests or capped lists. Unsupported syntaxes and dynamic declarations can be missed even on a complete scan.
- `functions` names up to 12 Go functions containing added lines. A caller with a `symbol` points to a matching selector in a changed file that imports the package. Verify resolution and shadowing. A package import alone says nothing about which function ran. `test_command` narrows the package command to a matching changed Go test when possible.


Read `brief.review_plan` in order. Each item identifies `path`, `status`, `side` and, when available, `line` and `url`. Use `reason` and `check` for the review task. `command` is an optional suggested Go package test to run from the repository root in a trusted checkout. Always inspect suggestions before running them.

`callers[]` and `tests[]` identify paths and file status. The match `kind` distinguishes a relative or configured JS/TS module import, an exact Go package import resolved from the nearest committed `go.mod`, or a paired test name such as `total_test.go` or `total.spec.ts`. A package match can include multiple files. Missing or duplicate module declarations prevent Go package matches. Simple JS/TS `expect` assertions on named imports can provide a short numeric, boolean or null example in `tests[].assertion`. Check the linked test before relying on it. For TypeScript and JavaScript aliases the command reads the committed root `tsconfig.json` or `jsconfig.json`, including `paths`, `baseUrl` and relative `extends`. Dynamic references, nested project configs, renamed paths and indirect tests can be missed. The legacy `blast_radius.importers` list also includes broader symbol guesses for non-Go files.

| `test_status` | Meaning |
| --- | --- |
| `changed` | At least one matching test was added, modified or renamed |
| `unchanged` | A test matches but was untouched |
| `removed` | A paired test was deleted without another matching update |
| `no_match` | No test matched the supported patterns |
| `unknown` | A scan limit prevented a complete search |

`brief.test_gaps` counts `unchanged`, `removed` and `no_match` source paths. Review it as a prompt to check coverage. With no direct Go match, `nearby_test` can point to an updated test in the same directory. It leaves the gap count unchanged. A test update alone does not establish coverage. Tests and stories stay in the inventory but are excluded from the ranked plan. Test status is omitted for deleted sources and unsupported paths.

The reference scan reads regular Go, JS, TS, Vue, Svelte, CSS, SCSS and Less source blobs outside `vendor`, `node_modules` and `dist`. It limits files to 512 KiB, total source to 32 MiB and references to 200 per target. Check `brief.scan_limited` before interpreting a low count.

```bash
ci-kit pr-brief --base main --json | jq '
  .brief.review_plan[] | select(.test_status == "removed" or .test_status == "unchanged")
  | {path, line, check, tests}'
```

A successful brief returns 0 even with test gaps. Invalid input and Git errors return 2. With `--json`, errors go to stderr. `--comment` attempts an update only with a GitHub PR event and token. Check `comment` for posting status separately.

## Optional model review

```bash
ci-kit pr-brief --base main --ai --llm vercel --model amazon/ergo-1.0 --decision-provider off
ci-kit pr-brief --base main --json --ai --llm anthropic --decision-provider typesafe
ci-kit pr-brief --base main --ai --llm off --decision-provider vercel
```

With `--ai`, auto selection uses the first available key in each row. Use `off` to disable one role. Override the models with `--model` and `--decision-model`.

| Role | Providers in order | Credentials in order |
| --- | --- | --- |
| Advice (`--llm`) | `openai`, `anthropic`, `vercel` | `OPENAI_API_KEY`, `ANTHROPIC_API_KEY`, `AI_GATEWAY_API_KEY` |
| Jev (`--decision-provider`) | `typesafe`, `vercel` | `TYPESAFE_API_KEY` or `JEV_API_KEY`, then `AI_GATEWAY_API_KEY` |

`analysis.advice` gives a review focus, rationale and verification step. The short report leads with the selected target, linked to the local file and line. Its one-based `target` points into the original `brief.review_plan`, which stays in local rank order. If the model abstains or chooses an unknown target, the local checks still appear.

Jev scores whether to seek extra review before merging in `analysis.review_score` from 0 to 1. Both are advisory. Missing keys or provider failures leave the deterministic plan intact. The command skips model calls when the plan is empty.

Providers receive counts and up to ten targets with filtered paths, status, categories, line references, added and removed line counts, separate package and module import counts, test counts, importer change flags, test status and the presence of a nearby Go test update. For Go, the metadata can include the HTTP method category and whether a changed test file appears to call the changed function. Test names and URL arguments stay local. Requests exclude code, assertion examples, links, PR prose and commit messages. Paths can still contain sensitive information. Enable this only where sharing metadata is authorized. Calls may incur charges.
