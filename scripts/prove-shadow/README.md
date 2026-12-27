# Observe prove on reviewed PRs

Run this aggregate-only pilot outside the checkout on a disposable,
credential-free Linux VM. It does not discover PRs, fetch refs, publish
results or change CI gates. It measures reproducibility and operational
coverage. Measuring bug recall still requires an independent oracle, as in
[the sealed evaluation](../prove-eval/README.md).

## Prepare one cohort

1. Independently choose eligible PRs for one repository and label known
   harmless changes **before** seeing prove reports. Keep ordinary PRs in
   the sample regardless of outcome. Only independently reviewed harmless
   changes qualify as controls. False means other PRs, including unlabeled
   ones.
2. Supply a clean local Git repository with trusted Git configuration,
   all required objects and both exact commits already present. Use a
   reviewed, installed ci-kit binary and this script outside the checkout.
   Verify their provenance and the [offline runtime](../prove-runtime/README.md)
   independently. Use a dedicated local Docker daemon, trusted Git and Docker
   executables on `/usr/local/bin:/usr/bin:/bin`, and a full local image ID.
   Disable external networking and process tracing. Keep credentials and
   unrelated data off the machine. Enforce resource limits and destroy the
   guest after use, including after timeouts.
3. Provide a private JSONL file with one unique ordered pair per line. Use
   full lowercase commit IDs. This example is illustrative.

```json
{"base":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","head":"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb","control":false}
```

Run with Python 3.9+ from a trusted directory.

```sh
python3 -I shadow.py "$index" --repo "$absolute_checkout" \
  --ci-kit "$absolute_binary" --sandbox "$image_id"
```

For cohorts sharing a dependency upgrade, add `--head-sandbox "$head_image_id"`.
Both IDs must match the corresponding replay command. Group PRs by
runtime pair and attribute changes to the combination of code and dependencies.

Use `--go-import example.org/team/project` for a reviewed legacy GOPATH
layout or `--resolve-js` for extensionless local JavaScript imports.
These settings apply to the whole cohort. Each replay must specify the
same layout. Keep the flags fixed when comparing two runs.

Add `--explore` to try more calls offline during the initial comparison.
JavaScript, TypeScript, Go and Java recombine scalar arguments from successful
calls. Python also uses coverage of edited lines to guide the search. The
same time budget applies. Replays still run one fixed call without exploration.

Each aggregate records its `policy` as `default`, `explore`, `proposals` or
`proposals+explore`, even when an archive contains only abstentions. Keep
one receipt per policy and compare runs on the same cohort separately.

The runner constructs its own offline arguments, clears inherited credentials
from the child environment and always requests Docker isolation. It never
evaluates a report command. For each change it checks the replay token
against the reported call and passes that single JSON case through a pipe
with `--recorded-only --inputs /dev/stdin`. Each replay must use the same
commits and images, report both requested image IDs, compare one call, and reproduce the input and both
outcomes. Reports and inputs remain in memory in the runner. It suppresses
child diagnostics and prints one aggregate. Protect the host, memory,
temporary checkout files and Docker daemon as sensitive.

## Repeat with archived proposals

Keep the same index, binary, commits and runtime IDs. The runner checks
that the checkout root is clean before and after each pilot. Store the
archive in a trusted, private directory outside the checkout. Use its
absolute canonical path. Create a regular `<base>-<head>.jsonl` file for
**every** ordered pair, including controls. Use a zero-byte file for no
suggestions. Missing files, links and files over 8 MiB are rejected.
Each line is a plain call accepted by `prove --proposals`, for example
`{"path":"delivery.py","function":"fee","args":[50]}`.

```sh
python3 -I shadow.py "$index" --repo "$absolute_checkout" \
  --ci-kit "$absolute_binary" --sandbox "$image_id" --proposals-dir "$archive"
```

To measure the full time to find a difference, use a copy of the index
with two additional integers on **every** row. Record the elapsed time
to prepare inputs and choose calls in `selection_ms` (at least 1). Set
`proposal_count` to the number of nonblank lines. Include the time for
an agent that proposed no calls and set that row's count to zero. Freeze
the index and archives together. A count mismatch aborts the run.

```json
{"base":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","head":"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb","control":false,"selection_ms":8300,"proposal_count":1}
```

Nonempty files go to the initial comparison via `--proposals /dev/stdin`.
The runner checks `proposals_loaded` against the nonempty line count. A mismatch counts as a failure. Replays still receive only the verified case. `prs_with_proposals` counts
nonempty files, `proposed_compared` sums `sources.proposed`, and
`verified_proposed_replays` counts verified changes attributed to proposals
in the initial report. The initial comparison timer excludes selection.
These counts cannot establish incremental bugs. An automatically generated
call can overlap a proposal, and a reproducible difference can be intentional.

## Interpret the counts

- `targets` sums the functions selected on each initial run. `exercised`
  counts targets with at least one usable direct comparison. `entered_via`
  counts additional Go targets reached through a verified caller on both
  revisions with `--explore`. It gives no direct comparison credit.
  The runner checks per-target counts, reported changes and caller references.
  Inconsistent reports count as failures. Paths and names stay local.
- `prs_with_exploration` counts PRs with at least one extra attempt.
  `exploration_attempts`, `exploration_compared` and `exploration_changes`
  sum the extra attempts, comparisons and reported changes. The latter
  two are included in `compared` and `changes`. Prove labels both ordinary
  and exploration probes as generated, so replay totals cover both.
- Initial PR statuses are mutually exclusive. `failure` includes invalid
  reports and setup errors. `partial`, `inconclusive`, `no_targets` and
  `timeout` are separate from `unchanged`. A timeout can include changes.
- `p50_ms` (upper median) and `p95_ms` (nearest rank) measure observed wall
  time for **all** initial runs, including fast failures and timeouts.
  Each initial run gets a 110-second work budget and 120-second outer
  timeout. A separate 120-second budget covers all replays for one PR.
  `changes` equals `verified_replays` plus `failed_replays` plus
  `replay_timeouts`. The last count includes remaining calls after that
  budget expires.
- A control with any reported change counts once toward `noisy_controls`,
  even when a replay fails. Other controls without a usable unchanged result
  count toward `unresolved_controls`. `control_noise` divides noisy controls
  by all controls and is null when no controls were enrolled. Inspect both
  counts before drawing conclusions. `control_noise_or_unresolved` combines
  them over all controls, as in the final gate.
- `charged_p50_ms` and `charged_p95_ms` count a partial, inconclusive,
  failed, timed out or zero-target comparison as 120 seconds. These times
  expose fast failures that lower the observed median.
- `with_selection_p50_ms` and `with_selection_p95_ms` add the recorded
  selection time to each charged duration before sorting. The count
  `with_selection_at_least_120s` includes runs that took exactly two minutes.
  All three are null for an untimed index.
- `through_replay_p50_ms` and `through_replay_p95_ms` include the initial
  comparison, all replay checks and selection time when supplied. A PR with
  any unverified change counts once in `prs_with_unverified_changes` and
  costs at least 120 seconds before adding selection. Longer times count in
  full. `through_replay_at_least_120s` counts PRs that reached two minutes.
  Use these figures to budget a pilot that repeats every reported change.
- `prs_with_skips` counts PRs per skip category. A PR can appear in several
  categories and at most once per category, even if both commits fail.
  Check `dependency` before preparing another runtime. Check `unsupported`
  and `base_rejected` before choosing new inputs. Only fixed categories
  appear in the output. Unknown reasons count as `other`.

Exit zero means an aggregate was produced. Review failures, coverage,
latency and control labels before deciding whether to expand the pilot.

## Check the runner

The Linux CI job pulls a digest-pinned Python image before running a
synthetic comparison. To repeat it with a local image on a disposable
Linux VM, run `bash scripts/prove-shadow/smoke.sh "$binary" "$image"`
from a trusted ci-kit build. Use an absolute binary path and a local
image ID. The test checks the guest UID, read-only snapshot, loopback-only
network, a changed fee, its replay and an equivalent edit. It repeats that
cohort with proposals and separately checks a different local head image.

For JavaScript, TypeScript and Go, use local Node 24 and Go 1.25 images.

```sh
bash scripts/prove-shadow/languages.sh "$binary" "$node_image" "$go_image"
```

The first repository changes a queue callback and a TypeScript price.
The second changes a Go callback while keeping its return value fixed.
The runner requires all three differences to replay with the same import
settings. Both scripts create disposable synthetic repositories.
