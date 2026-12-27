# Sealed evaluation for ci-kit prove

Run this scorer under independent custody, outside the build workspace. It contains **no benchmark cases**. The tests use invented results and a fake Docker executable. Passing them checks the protocol only.

## Freeze before running

1. Pin the candidate binary, evaluation code, toolchains, controls, eligibility rules and hidden assertions. Record the digests independently. Keep the corpus, logs and per-case judgments away from anyone tuning the candidate.
2. Write a private JSONL index. Every row needs a unique opaque string `id`, `source` from `BugsInPy`, `BugsJS` or `Go`, and `control: false`. Go rows must include `fixed_at`, the upstream fixing commit’s RFC 3339 timestamp. Verify it separately against project history. The scorer requires a date on or after 1 January 2027 UTC and rejects future timestamps. The date stays private. Harmless changes use `source: "Control"` and `control: true`. Curate one row per distinct fix or control. Freeze the exact file's SHA-256 before evaluating.
3. For each bug, create a clean repository with the **fixed** snapshot as base and **buggy** snapshot as head. Use fresh commit metadata. Keep the shared pre-fix tests if they were already public inputs. Remove regression tests, hidden test fixtures, test patches, original Git history, solution text and hidden labels from **both** trees and all reachable or dangling Git objects. For controls, use reviewed harmless changes in their original direction. Provision identical dependencies on both sides. Give the candidate no access to the evaluator, network, credentials, shared caches or other cases.
4. Keep tests in a separate environment. Run the same hidden assertion on both snapshots. A setup failure, import error, unrelated exception, timeout or flaky failure cannot validate a bug. Freeze a judge that verifies a reported call exhibits the specific failure checked by the assertion. A practical strict judge compares the function, input, return values or exceptions and mutations against independent traces of that assertion. More general witnesses need a predeclared semantic check. Merely touching the same file or function is insufficient.

For projects that need an import layout, freeze the optional index fields
`"go_import":"example.org/team/project"` or `"resolve_js":true` before
testing. Use the same [project settings](../../docs/prove.md#opt-in-project-layouts)
on both revisions and across input policies. The driver applies them to
comparison and replay and rejects a replay that changes or omits them.
Only the public import path and loader flag reach the candidate.

## Reference Docker runner

Use a dedicated disposable evaluator VM and an isolated Docker daemon. Prepare two independently built Linux images per case. Each needs a readable `/repo`, GNU `/usr/bin/timeout` and tools that work as UID/GID 65532 with a read-only root and writable `/tmp`. Preinstall dependencies. The driver uses local image IDs, never pulls images, disables container networking, drops capabilities, limits processes, CPU and memory, and mounts no host directories. Use a stronger isolation driver if required. Container controls alone cannot certify that test data was kept out of an image.

- The public image contains only the clean comparison repository and pinned candidate at `/opt/ci-kit`, with its runtimes. The scorer constructs the command arguments. It never evaluates the report's command as shell text.
- The private oracle image contains `/opt/verify` and `/opt/judge`. Each exits zero with a single JSON response. Verify runs the hidden check, emitting the public commits as `base` and `head` plus `base_test` and `head_test` statuses. Use `pass` on the fixed side and `assertion_failed` on the buggy side, or `pass` on both for a valid control. Use `unconfirmed` for ineligible observations. Judge receives the replayed change via JSON on stdin and emits a boolean field `relevant`. Treat every witness as untrusted data. Run each tool in a fresh container.
- Prepare a private JSON object keyed by the exact index IDs. Each value has `public` and `oracle` fields containing full lowercase `sha256:` image IDs. Freeze this mapping separately. Give each case its own pair. The scorer rejects image reuse across cases or roles.

```sh
go build -o /tmp/prove-eval ./scripts/prove-eval
/tmp/prove-eval --index "$INDEX" --sha256 "$INDEX_SHA256" \
  --images "$IMAGES" --images-sha256 "$IMAGES_SHA256"
```

An existing isolation service can replace the image flags with `--isolated-runner /absolute/path/to/trusted-driver`. The executable receives one JSON object on stdin containing `id` and `task`. For `verify` return the verification response above. For `run` execute the supplied `argv` array in a fresh clean sandbox and return `exit_code` and the decoded JSON `report`. For `judge` check the `witness` field and return `relevant`. Never forward the private ID, environment or protocol envelope to the candidate. The scorer trusts this driver and cannot enforce its isolation or judge quality. Enforce child cleanup independently when a driver is interrupted.

## Reading the aggregate

Forward the complete command report, including `targets`, `exercised`, `coverage` and `sources`. The scorer reconciles per-target counts with every reported change and checks source totals against the frozen input policy. An unchanged result requires a usable comparison on every discovered target. A replay needs one comparison from `sources.replay` on the reported target. These checks cannot detect a target omitted by discovery.

Use the exact lowercase oracle fields above. Use `unconfirmed` for a test that could not establish eligibility and `{"relevant":false}` for an unrelated witness. A malformed oracle response or failed replay driver counts as a runner error. The scorer rejects repeated revision pairs in either direction.

Standard output contains one aggregate JSON object. The scorer counts each confirmed fix once, including misses caused by unsupported code, invalid replays, unrelated differences and comparison failures. A hit requires an input matching the replay token, matching revision IDs, a fresh one-call replay with the same results, and a positive oracle judgment. Controls count at most once even if the tool reports many differences. Unresolved controls count against the gate. `oracle_excluded` reports cases that lacked the required test outcomes. Investigate exclusions under custody before drawing conclusions.

Timing covers the initial comparison including runner startup. Oracle qualification and independent replay checks are outside that measurement. Errors, timeouts, partial runs and zero coverage are charged 120 seconds. The scorer uses the upper median for typical latency and also reports p95. Each case has a separate two-minute budget for replay and judgment.

Exit 0 requires at least 300 confirmed bugs across all three sources, at least 90% recall, at least 100 eligible harmless controls, at most 5% noisy or unresolved controls combined, an upper median below 120 seconds and no runner errors. The 100-control minimum and upper median are evaluation choices. Exit 1 means the gate was unmet. Exit 2 means invalid setup. A failed gate calls for a new independent holdout before any further final claim. Share only the aggregate with builders.

## Compare exploration

For a separate run, freeze `"explore":true` on every row. Prove uses
`--explore` only on the initial comparison. The report appends `+explore`
to the input policy and totals attempts, comparisons and changes. These
counts measure additional work. An extra difference can occur on a bug
that the default run also exposed. Compare independently verified hits
on the same cohort. Keep the original time budget and evidence requirements.

## Compare agent-selected inputs

Keep the original index and run the default arm first. For a separate assisted run, freeze the same cases with a positive integer `selection_ms` on every row, including controls. Mixed policies are rejected. Record the actual elapsed time to prepare that case's calls, including source preparation and agent inference. Do not allocate a shared batch time across individual PRs. Keep timeouts in the cohort. Freeze the prompts, chooser, per-case timing records and new image map before scoring.

Use an independent input chooser that sees only public production code and the same permitted context for every case. Exclude labels, test changes, hidden assertions, issue descriptions and expected results. Store that case's JSONL calls at `/opt/choices.jsonl` in its public image. The scorer adds `--chosen /opt/choices.jsonl` only for initial comparison. Exact replay must still work without loading those calls. The summary reports `input_policy` as `default` or `default+chosen`. Selection time reduces the two-minute budget. Cases whose selection alone exhausts the budget count as misses or unresolved controls.

## Compare offline proposals

For speculative calls, freeze a separate index with positive `selection_ms`
and nonnegative integer `proposal_count` on **every** row. Count nonblank
lines before deduplication. Use zero for an explicit abstention and charge
the actual selection time. Omit `ai_rounds`. Use the same independent
chooser and isolation rules as for reviewed calls.

When the count is positive, place the frozen JSONL in `/opt/proposals.jsonl`
in that case’s public image. Only the initial comparison receives
`--proposals /opt/proposals.jsonl`. The scorer checks the loaded count and
reports `default+proposals`. A mismatched count is a runner error.
`proposals_compared` can be lower than `proposals_loaded` because of
duplicates, limits, unsupported inputs or calls that throw on the base.
The judge still requires a matching witness and an independent replay.
Keep the image hashes pinned. Counts alone cannot verify input contents.

## Replay automatic model selection offline

For the automated input policy, freeze a positive `selection_ms` and the same `ai_rounds` (1–3) on **every** index row. This selects `default+frozen-model` for the aggregate. Use a separate index from the JSONL policy. The scorer includes this elapsed time in the two-minute budget and reports the number of cases with model comparisons.

1. In an isolated public guest, capture the exact bytes of the candidate’s Claude CLI request on stdin using a recording stand-in. Check that the request contains only approved public source and counts. Keep hidden assertions, labels, private IDs and other cases out of the chooser. Never place provider credentials or a network connection in a guest.
2. On a trusted separate host run the frozen chooser with the approved request. Store the exact JSON answer in that case’s response map under the lowercase SHA-256 of the request bytes. Use no extra newline in the digest. For subsequent rounds supply earlier answers to a fresh guest, capture the next request and repeat. Measure all preparation, guest startup and selection time per case, including failed attempts. Freeze the map and timing before scoring. Use an empty map for a case with no eligible request.
3. Build `go build -o claude ./scripts/prove-eval/frozen` for the guest OS and architecture. Install that binary as the **only** executable named `claude` on the guest’s absolute PATH. Place just the current case’s read-only map at `/opt/prove-replies.json`. Values are objects of the form `{"calls":["<one JSON call>"]}`. Freeze the image. Never use a logged-in CLI in the scoring environment.
4. Run the ordinary scorer. The comparison adds `--ai --llm claude-cli --ai-rounds N`. Every request must match its frozen bytes. A transport failure on an otherwise usable report is a runner error. The independent replay receives no AI flags. The candidate does not see selection time or case labels.

The scorer trusts the custodian’s clock, mapping, provenance review and isolation boundary. It cannot establish that a response came from a particular provider. Retain the frozen binary, provider/model identity, prompt, request bytes, responses, approval and timings under independent custody.
