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
    and .verified_replays == .changes and .controls == 1
    and .noisy_controls == 0 and .unresolved_controls == 0' "$work/result"
