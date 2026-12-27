# Sealed evaluation for ci-kit prove

Run this scorer under independent custody, outside the build workspace. It contains **no benchmark cases**. The tests use invented results and a fake Docker executable. Passing them checks the protocol only.

## Freeze before running

1. Pin the candidate binary, evaluation code, toolchains, controls, eligibility rules and hidden assertions. Record the digests independently. Keep the corpus, logs and per-case judgments away from anyone tuning the candidate.
2. Write a private JSONL index. Every row needs a unique opaque string `id`, `source` from `BugsInPy`, `BugsJS` or `Go`, and `control: false`. Go rows must include `fixed_at`, the upstream fixing commit’s RFC 3339 timestamp. Verify it separately against project history. The scorer requires a date on or after 1 January 2027 UTC and rejects future timestamps. The date stays private. Harmless changes use `source: "Control"` and `control: true`. Curate one row per distinct fix or control. Freeze the exact file's SHA-256 before evaluating.
3. For each bug, create a clean repository with the **fixed** snapshot as base and **buggy** snapshot as head. Use fresh commit metadata. Keep the shared pre-fix tests if they were already public inputs. Remove regression tests, hidden test fixtures, test patches, original Git history, solution text and hidden labels from **both** trees and all reachable or dangling Git objects. For controls, use reviewed harmless changes in their original direction. Provision identical dependencies on both sides. Give the candidate no access to the evaluator, network, credentials, shared caches or other cases.
4. Keep tests in a separate environment. Run the same hidden assertion on both snapshots. A setup failure, import error, unrelated exception, timeout or flaky failure cannot validate a bug. Freeze a judge that verifies a reported call exhibits the specific failure checked by the assertion. A practical strict judge compares the function, input, return values or exceptions and mutations against independent traces of that assertion. More general witnesses need a predeclared semantic check. Merely touching the same file or function is insufficient.

## Reference Docker runner

Use a dedicated disposable evaluator VM and an isolated Docker daemon. Prepare two independently built Linux images per case. Each needs a readable `/repo`, GNU `/usr/bin/timeout` and tools that work as UID/GID 65532 with a read-only root and writable `/tmp`. Preinstall dependencies. The driver uses local image IDs, never pulls images, disables container networking, drops capabilities, limits processes, CPU and memory, and mounts no host directories. Use a stronger isolation driver if required. Container controls alone cannot certify that test data was kept out of an image.

- The public image contains only the clean comparison repository and pinned candidate at `/opt/ci-kit`, with its runtimes. The scorer constructs the command arguments. It never evaluates the report's command as shell text.
- The private oracle image contains `/opt/verify` and `/opt/judge`. Each exits zero with a single JSON response. Verify runs the hidden check, emitting the public commits as `base` and `head` plus `base_test` and `head_test` statuses. Use `pass` on the fixed side and `assertion_failed` on the buggy side, or `pass` on both for a valid control. Use `unconfirmed` for ineligible observations. Judge receives the replayed change via JSON on stdin and emits a boolean field `relevant`. Treat every witness as untrusted data. Run each tool in a fresh container.
- Prepare a private JSON object keyed by the exact index IDs. Each value has `public` and `oracle` fields containing full lowercase `sha256:` image IDs. Freeze this mapping separately. No public image can also serve as an oracle.

```sh
go build -o /tmp/prove-eval ./scripts/prove-eval
/tmp/prove-eval --index "$INDEX" --sha256 "$INDEX_SHA256" \
  --images "$IMAGES" --images-sha256 "$IMAGES_SHA256"
```

An existing isolation service can replace the image flags with `--isolated-runner /absolute/path/to/trusted-driver`. The executable receives one JSON object on stdin containing `id` and `task`. For `verify` return the verification response above. For `run` execute the supplied `argv` array in a fresh clean sandbox and return `exit_code` and the decoded JSON `report`. For `judge` check the `witness` field and return `relevant`. Never forward the private ID, environment or protocol envelope to the candidate. The scorer trusts this driver and cannot enforce its isolation or judge quality. Enforce child cleanup independently when a driver is interrupted.

## Reading the aggregate

Standard output contains one aggregate JSON object. The scorer counts each confirmed fix once, including misses caused by unsupported code, invalid replays, unrelated differences and comparison failures. A hit requires an input matching the replay token, matching revision IDs, a fresh one-call replay with the same results, and a positive oracle judgment. Controls count at most once even if the tool reports many differences. Unresolved controls count against the gate. `oracle_excluded` reports cases that lacked the required test outcomes. Investigate exclusions under custody before drawing conclusions.

Timing covers the initial comparison including runner startup. Oracle qualification and independent replay checks are outside that measurement. Errors, timeouts, partial runs and zero coverage are charged 120 seconds. The scorer uses the upper median for typical latency and also reports p95. Each case has a separate two-minute budget for replay and judgment.

Exit 0 requires at least 300 confirmed bugs across all three sources, at least 90% recall, at least 100 eligible harmless controls, at most 5% noisy or unresolved controls combined, an upper median below 120 seconds and no runner errors. The 100-control minimum and upper median are evaluation choices. Exit 1 means the gate was unmet. Exit 2 means invalid setup. A failed gate calls for a new independent holdout before any further final claim. Share only the aggregate with builders.

## Compare agent-selected inputs

Keep the original index and run the default arm first. For a separate assisted run, freeze the same cases with a positive integer `selection_ms` on every row, including controls. Mixed policies are rejected. Record the actual elapsed time to prepare that case's calls, including source preparation and agent inference. Do not allocate a shared batch time across individual PRs. Keep timeouts in the cohort. Freeze the prompts, chooser, per-case timing records and new image map before scoring.

Use an independent input chooser that sees only public production code and the same permitted context for every case. Exclude labels, test changes, hidden assertions, issue descriptions and expected results. Store that case's JSONL calls at `/opt/choices.jsonl` in its public image. The scorer adds `--chosen /opt/choices.jsonl` only for initial comparison. Exact replay must still work without loading those calls. The summary reports `input_policy` as `default` or `default+chosen`. Selection time reduces the two-minute budget. Cases whose selection alone exhausts the budget count as misses or unresolved controls.
