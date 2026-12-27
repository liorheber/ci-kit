#!/usr/bin/env bash
# Synthetic Docker checks. Use an absolute binary and preloaded image IDs.
set -euo pipefail
binary="${1:?expected ci-kit binary}"
node_image="${2:?expected Node 24 image}"
go_image="${3:?expected Go image}"
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

commit_fixture() {
    git -C "$repo" add .
    git -C "$repo" -c user.name=Example -c user.email=example@example.invalid \
        -c commit.gpgsign=false commit -qm "$1"
    git -C "$repo" rev-parse HEAD
}

compare() {
    local image=$1 expected=$2
    shift 2
    printf '{"base":"%s","head":"%s","control":false}\n' "$base" "$head" >"$work/index"
    python3 -I "$(dirname "$0")/shadow.py" "$work/index" --repo "$repo" \
        --ci-kit "$binary" --sandbox "$image" "$@" >"$work/report"
    cat "$work/report"
    jq -e --argjson count "$expected" '.changed == 1 and .changes == $count
        and .verified_replays == $count and .failed_replays == 0' "$work/report"
}

repo="$work/node"
git init -q "$repo"
cat >"$repo/jobs.mjs" <<'JS'
import {bonus} from './bonus'
export function schedule(worker, concurrency) {
  return {
    push(item, priority, callback) {
      worker(item, (err, value) => callback(err, value + (concurrency === 1 ? bonus(priority) : 0)))
    }
  }
}
JS
echo 'export const bonus = n => n' >"$repo/bonus.js"
echo '{"type":"module"}' >"$repo/package.json"
echo 'export function charge(n: number) { return n === 0 ? 5 : n }' >"$repo/cart.ts"
base=$(commit_fixture 'Add priority and empty cart fees')
sed -i 's/bonus(priority)/0/' "$repo/jobs.mjs"
sed -i 's/? 5 :/? 6 :/' "$repo/cart.ts"
head=$(commit_fixture 'Change both fees')
compare "$node_image" 2 --resolve-js

repo="$work/go"
git init -q "$repo"
cat >"$repo/notify.go" <<'GO'
package notify
func Export(write func(int)) int {
    write(7)
    return 1
}
GO
base=$(commit_fixture 'Send event 7')
sed -i 's/write(7)/write(8)/' "$repo/notify.go"
head=$(commit_fixture 'Send event 8')
compare "$go_image" 1 --go-import example.org/team/notify
