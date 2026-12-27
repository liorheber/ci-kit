# ci-kit prove

Compare the same function calls on two Git commits. Each confirmed difference includes a concrete input, the old and new outcomes and a command that replays that call. A reviewer decides whether the change is wanted. This preview runs offline without a model key. [PR Brief](pr-brief.md) remains separate and never runs tests.

## Start with a preview

Build this revision of ci-kit with `go install ./cmd/ci-kit` and put the installed binary on PATH. The v0.4.0 release predates this command. From the **target repository root**, inspect the files first.

```sh
ci-kit schema prove
ci-kit prove --dry-run --base origin/main --head HEAD --json
```

Use the actual PR base and head SHAs in CI. To compare against a branch's common ancestor, supply `--base "$(git merge-base origin/main HEAD)"`. The command compares the exact commits in the specified order, even when the head is an ancestor of the base. Dirty edits are excluded. Preview lists candidate source files without loading a runtime.

### Isolation

Importing a module or compiling a package can run arbitrary code. For other people's projects, use a disposable runner without credentials, with a reviewed local Docker runtime image. Preinstall the relevant runtimes and dependencies. The image must include `sleep` and must contain no credentials. Inspect the image ID before running.

```sh
image=$(docker image inspect --format '{{.Id}}' ci-kit-runtime:local) &&
  ci-kit prove --sandbox "$image" --base origin/main --head HEAD --json
```

`--sandbox` requires a local `sha256:` image ID. Each revision gets a separate container with networking disabled, a read-only snapshot mounted at `/src`, a non-root user, a private writable `/tmp`, resource limits and no host credential mounts. Containers last for the comparison. The tool never pulls an image or falls back to local execution. Use a dedicated disposable VM as the outer boundary for untrusted changes. Do not put secrets in Git, the image, fixtures or results. Git archives honor export attributes. Symlinks and submodules are omitted. Archives are capped at 512 MiB and 100,000 entries per revision.

`--trust` executes code **with local user permissions**. Use it only for reviewed local examples or inside your own isolated guest. Temporary directories and a restricted environment cannot prevent access to host files or the network. Both revisions share the host toolchain. `--node-modules` explicitly allows both trusted revisions to resolve the checkout's installed Node packages. For sandboxed Node projects put equivalent dependencies in the runtime image at `/node_modules`.

## Record and choose inputs

Use sanitized calls captured by a test harness, literal examples or inputs chosen by an agent. Each line of `calls.jsonl` names a repository-relative source path, function, positional argument array and optional Python keyword arguments.

```jsonl
{"path":"pricing.py","function":"shipping","args":[50]}
{"path":"inventory.js","function":"available","args":[1]}
{"path":"limits.ts","function":"canRetry","args":[3]}
{"path":"discount.go","function":"Discount","args":[10]}
```

For stateful code, add `"prior_args":[[5],[6]]` to a case. Each array is a positional call to the same function, in order, before the observed call. Prove runs the sequence in a fresh process on each side. A failed setup is reported as a skip. Only the last call supplies the compared result. Up to 32 prior calls can establish module or package state. Instance methods may create a fresh receiver for each call.

For the reviewed four-function example, the following saves the checked calls for reuse.

```sh
ci-kit prove --trust --base HEAD^ --inputs calls.jsonl --pr-body pr.md \
  --save-inputs checked.jsonl --json > report.json
ci-kit prove --trust --base HEAD^ --recorded-only --inputs checked.jsonl
```

By default the CLI prioritizes explicit calls, including callers in unchanged files. It adds visible base-test literals, probes derived from changed functions on both sides and variations of examples. A supplied input can exercise a caller when automatic discovery misses a helper. `--recorded-only` restricts execution to exactly the supplied unique calls. The [optional Python recorder](../scripts/prove-record/README.md) captures runtime calls in a trusted test process.

`--save-inputs` writes compared inputs to a new private file only if calls were compared. It never replaces an existing file. Keep recordings, reports and shell history private. They contain literal input data, return values and potentially PR text. Replay uses reversible base64url encoding. The limit is 32 KiB per case, 8 MiB per input file and 2,048 distinct calls per function by default. Set `--max-inputs` between 1 and 10,000. The default `--timeout 110s` is a work budget. Git setup and cleanup can add time.

## Read a result

For a change from `subtotal >= 50` to `subtotal > 50`, the report shows `shipping(50)` returning `0` on the base and `5` on the head. Inspect `changes[].replay` and run it from that checkout. It carries both immutable SHAs and the call. The original input file is unnecessary. Preserve the runtime, dependencies and sandbox. Never evaluate commands from untrusted reports.

- Each difference must reproduce twice in fresh processes with the call alone. The result compares returned data, exception type or Go error, and observable argument mutations. Maps are compared independent of key order. Exact temporary snapshot prefixes are normalized. State left on disk may persist within one comparison.
- The input source is `recorded`, `test`, `generated` or `replay`. An automatically generated call rejected by the base is skipped unless you pass `--include-rejected`. Explicit examples and base test calls also check error-to-success transitions. Exception message wording is ignored in Python and JavaScript.
- `--pr-body pr.md` sets `mentioned` to a literal match heuristic. A line must name the function and at least one argument or result. Inspect `evidence` for the matching line. False means no such match was found. Null means unknown. A match does not prove intent. Unmentioned concrete examples and new exceptions usually come first. Very small numeric differences appear later, preserving exact values.
- Check `status`, `compared`, `sources` and `skipped` together. Coverage is limited to those calls. A change can coexist with skips or a timeout.

| Exit | Interpretation |
| --- | --- |
| 0 | Preview, no applicable files (`no_targets`), or no difference among usable calls (`unchanged`). |
| 1 | At least one confirmed behavior difference. Inspect the report even after a timeout. |
| 2 | Invalid input, runtime failure, partial coverage, inconclusive result or timeout without a confirmed difference. |

With `--json`, completed comparisons write a report to stdout. Setup errors write the standard error object to stderr. `ci-kit schema prove` lists the fields and flags.

## Runtime coverage

| Runtime | Supported starting points | Common gaps |
| --- | --- | --- |
| Python 3.9+ | Top-level functions, coroutines, static and class methods, methods on zero-argument instances, JSON arguments and kwargs | Native dependencies, generators, required constructors, decorated functions and complex objects |
| JavaScript and TypeScript | CommonJS and ES module exports, exported methods, async calls, some direct callers of changed helpers | Bundler aliases, JSX, custom loaders, required constructors. Use Node 24 for erasable TypeScript with native module resolution. |
| Go 1.22.2+ | Buildable packages, unexported functions, variadic calls, multiple results, panics, errors and methods with the receiver as argument zero | Generic functions, custom build tags, cgo, missing modules and non-JSON values. Use vendored dependencies for offline sandbox runs. |

Automatic discovery is bounded to edited function bodies and selected nearby test examples. It can miss constant changes, renames, added or removed functions and code reached through complex callers. Replays execute one observed call with any explicit prior calls. Multi-function sessions, network interactions, database writes, logging and timing effects are outside the comparison contract. Rechecks reduce noise but cannot prove determinism.

## GitHub Actions

Use a dedicated disposable runner with Docker, jq, a trusted prebuilt ci-kit binary on PATH and a preinstalled runtime image. Set the repository variable `PROVE_RUNTIME_ID` to that image's full local SHA-256 ID. This opt-in example skips fork and Dependabot PRs. Keep the runner free of secrets. Do not build the tool or runtime image from a PR under review. Configure runner access outside the workflow so an edited workflow cannot gain privileges.

```yaml
name: Compare behavior
on: pull_request
permissions:
  contents: read
jobs:
  prove:
    if: github.event.pull_request.head.repo.full_name == github.repository && github.actor != 'dependabot[bot]'
    runs-on: [self-hosted, ephemeral-prove]
    timeout-minutes: 5
    steps:
      - uses: actions/checkout@11d5960a326750d5838078e36cf38b85af677262
        with:
          fetch-depth: 0
          persist-credentials: false
      - name: Compare the PR commits
        shell: bash
        env:
          BASE: ${{ github.event.pull_request.base.sha }}
          HEAD_SHA: ${{ github.event.pull_request.head.sha }}
          IMAGE: ${{ vars.PROVE_RUNTIME_ID }}
        run: |
          set -euo pipefail
          body="$RUNNER_TEMP/pr.md"
          report="$RUNNER_TEMP/prove.json"
          jq -r '.pull_request.body // ""' "$GITHUB_EVENT_PATH" > "$body"
          code=0
          ci-kit prove --sandbox "$IMAGE" --base "$BASE" --head "$HEAD_SHA" \
            --pr-body "$body" --json > "$report" || code=$?
          if [[ -s "$report" ]]; then
            jq '{status, compared, changes: (.changes | length), skipped: (.skipped | length)}' "$report"
          fi
          exit "$code"
```

Only the aggregate is logged. Review the full evidence in a private environment. Never grant a PR write access for this job. The example preserves exit 1 even for a deliberate change. Decide whether to make this an advisory or required job.

## Checks for coding agents

Before calling a PR done, verify the base and head, check the file preview, then compare in isolation. For each high-priority change, inspect the input and both outcomes. Replay the exact call, check the caller's contract and add a focused regression test if the behavior is unwanted. State uncovered targets explicitly. A zero count on an untested path is unknown.

For local development see the [synthetic trial](../scripts/prove-trial/README.md). It checks the machinery. The [independent evaluator](../scripts/prove-eval/README.md) requires a sealed data set and a separate hidden assertion that passes on the fixed revision and fails on the buggy revision. Keep model access, hidden tests and test-specific hints out of both candidate snapshots. No performance target is claimed by this preview.
