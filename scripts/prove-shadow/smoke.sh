#!/usr/bin/env bash
# CI integration test with synthetic commits and a preloaded Python image.
set -euo pipefail

binary="${1:?expected absolute ci-kit path}"
image="${2:?expected local Python image ID}"
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
repo="$work/repo"
git init -q "$repo"
git -C "$repo" config user.name Example
git -C "$repo" config user.email example@example.invalid

# Fail the import if the call is outside the intended container boundary.
cat >"$repo/delivery.py" <<'PY'
import os
import socket

assert os.getuid() == 65532
assert os.statvfs("/src").f_flag & os.ST_RDONLY
assert {name for _, name in socket.if_nameindex()} == {"lo"}
assert "CI_KIT_HOST_ONLY" not in os.environ

def fee(total: int):
    return 0 if total >= 50 else 5
PY

commit_example() {
    git -C "$repo" add delivery.py
    git -C "$repo" -c commit.gpgsign=false commit -qm "$1"
    git -C "$repo" rev-parse HEAD
}
base=$(commit_example "Free delivery from 50")
sed -i 's/total >= 50/total > 50/' "$repo/delivery.py"
head=$(commit_example "Exclude the threshold")
sed -i 's/total > 50/50 < total/' "$repo/delivery.py"
control=$(commit_example "Reverse operands")

printf '{"base":"%s","head":"%s","control":false}\n' "$base" "$head" >"$work/index"
printf '{"base":"%s","head":"%s","control":true}\n' "$head" "$control" >>"$work/index"
CI_KIT_HOST_ONLY=fixture python3 -I "$(dirname "$0")/shadow.py" "$work/index" \
    --repo "$repo" --ci-kit "$binary" --sandbox "$image" >"$work/result"
cat "$work/result"
jq -e '.prs == 2 and .changed == 1 and .unchanged == 1 and .changes > 0
    and .targets == 2 and .exercised == 2 and .entered_via == 0
    and .verified_replays == .changes and .controls == 1
    and .noisy_controls == 0 and .unresolved_controls == 0
    and .prs_with_proposals == 0 and .proposed_compared == 0
    and .prs_with_unverified_changes == 0 and .through_replay_p50_ms >= .charged_p50_ms
    and .control_noise_or_unresolved == 0 and .charged_p50_ms == .p50_ms' "$work/result"

# Repeat the exact cohort with one proposed call and one explicit abstention.
archive="$work/proposals"
mkdir "$archive"
printf '%s\n' '{"path":"delivery.py","function":"fee","args":[50]}' >"$archive/$base-$head.jsonl"
: >"$archive/$head-$control.jsonl"
jq -c '. + {selection_ms: 1000, proposal_count: (if .control then 0 else 1 end)}' "$work/index" >"$work/timed"
python3 -I "$(dirname "$0")/shadow.py" "$work/timed" --repo "$repo" \
    --ci-kit "$binary" --sandbox "$image" --proposals-dir "$archive" --resolve-js >"$work/result"
jq -e '.prs == 2 and .changed == 1 and .unchanged == 1 and .controls == 1
    and .prs_with_proposals == 1 and .proposals_loaded == 1 and .proposed_compared == 1
    and .through_replay_p50_ms >= .with_selection_p50_ms
    and .with_selection_p50_ms == (.charged_p50_ms + 1000)
    and .verified_proposed_replays == 1 and .verified_replays == .changes
    and .noisy_controls == 0 and .unresolved_controls == 0' "$work/result"

# Two locally pinned images simulate a dependency returning a different
# version. No build context, installer or fetch is involved.
container=$(docker create --pull=never --network=none "$image" python3)
cleanup_images() {
    docker rm -v "$container" >/dev/null
    if [[ -n "${other:-}" ]]; then docker image rm "$other" >/dev/null; fi
    rm -rf "$work"
}
trap cleanup_images EXIT
other=$(docker commit --change 'ENV EXAMPLE_VERSION=second' "$container")
cat >"$repo/delivery.py" <<'PY'
import os
def version():
    return os.environ.get("EXAMPLE_VERSION", "first")
PY
base=$(commit_example "Use the shipped dependency")
sed -i 's/    return os.environ/    # Update the runtime\n    return os.environ/' "$repo/delivery.py"
head=$(commit_example "Update the dependency")
printf '{"base":"%s","head":"%s","control":false}\n' "$base" "$head" >"$work/index"
python3 -I "$(dirname "$0")/shadow.py" "$work/index" --repo "$repo" \
    --ci-kit "$binary" --sandbox "$image" --head-sandbox "$other" >"$work/result"
cat "$work/result"
jq -e '.changed == 1 and .verified_replays == 1 and .changes == 1' "$work/result"

# Promote one observed difference, then enforce it with a base contract
# even when the PR deletes the policy. A stale expectation must fail closed.
prove_gate() {
    CI_KIT_HOST_ONLY=fixture "$binary" prove --cwd "$repo" --json --sandbox "$image" --base "$base" --head "$head" --recorded-only "$@" >"$work/gate"
}
echo '{"path":"delivery.py","function":"version","args":[]}' >"$work/call"
status=0
prove_gate --head-sandbox "$other" --inputs "$work/call" --save-contract "$repo/review.jsonl" || status=$?
test "$status" -eq 1
jq -e '.saved_contract == 1' "$work/gate"
sed 's/"first"/"stale"/' "$repo/review.jsonl" >"$repo/stale.jsonl"
git -C "$repo" add review.jsonl stale.jsonl
base=$(commit_example "Protect the runtime response")
git -C "$repo" rm -q review.jsonl stale.jsonl
head=$(commit_example "Drop the local checks")
prove_gate --gate review.jsonl
jq -e '.gate.status=="passed" and .gate.verified==1 and .compared==1' "$work/gate"
status=0
prove_gate --gate stale.jsonl || status=$?
test "$status" -eq 2
jq -e '.gate.status=="incomplete" and .gate.cases[0].reason=="contract_base_mismatch"' "$work/gate"
status=0
prove_gate --gate review.jsonl --head-sandbox "$other" || status=$?
test "$status" -eq 1
jq -e '.gate.status=="blocked" and .changes[0].input.source=="contract" and .changes[0].before.value=="first" and .changes[0].after.value=="second"' "$work/gate"

# Exercise the same private-report wrapper used by the composite action.
action="$(cd "$(dirname "$0")/../../actions/prove" && pwd)/check.sh"
(
    cd "$repo"
    export PROVE_BIN="$binary" PROVE_IMAGE="$image" PROVE_DISCOVER=false
    export PROVE_BASE="$base" PROVE_HEAD="$head" PROVE_GATE=review.jsonl
    export RUNNER_TEMP="$work" GITHUB_OUTPUT="$work/outputs" GITHUB_STEP_SUMMARY="$work/summary"
    bash "$action"
    grep -qx 'status=passed' "$GITHUB_OUTPUT"
    export PROVE_GATE=stale.jsonl
    status=0
    bash "$action" || status=$?
    test "$status" -eq 2
    grep -qx 'status=incomplete' "$GITHUB_OUTPUT"
    sed -i 's/"first"/"third"/' delivery.py
    PROVE_HEAD=$(commit_example "Change the default version")
    status=0
    bash "$action" || status=$?
    test "$status" -eq 1
    grep -qx 'status=blocked' "$GITHUB_OUTPUT"
    if grep -Eq 'first|third|delivery.py|--replay' "$GITHUB_OUTPUT" "$GITHUB_STEP_SUMMARY"; then exit 1; fi
)
