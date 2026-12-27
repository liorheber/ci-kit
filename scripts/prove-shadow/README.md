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

The runner constructs its own offline arguments, clears inherited credentials
from the child environment and always requests Docker isolation. It never
evaluates a report command. For each change it checks the replay token
against the reported call and passes that single JSON case through a pipe
with `--recorded-only --inputs /dev/stdin`. Each replay must use the same
commits and images, report both requested image IDs, compare one call, and reproduce the input and both
outcomes. Reports and inputs remain in memory in the runner. It suppresses
child diagnostics and prints one aggregate. Protect the host, memory,
temporary checkout files and Docker daemon as sensitive.

## Interpret the counts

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
network, a changed fee, its replay and an equivalent edit. A second run verifies a difference caused by a separate local head image.
