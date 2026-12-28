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

# Neither suggestion reaches the new rate. The combination must replay
# independently without forwarding the archive or exploration flag.
cat >"$repo/freight.mjs" <<'JS'
export function freight(region, service) {
  const distant = region.startsWith('far-')
  const urgent = service.endsWith('-air')
  return distant && urgent ? 17 : 5
}
JS
base=$(commit_fixture 'Add regional rates')
sed -i 's/? 17 :/? 19 :/' "$repo/freight.mjs"
head=$(commit_fixture 'Raise air rate')
mkdir -m 700 "$work/choices"
cat >"$work/choices/$base-$head.jsonl" <<'JSON'
{"path":"freight.mjs","function":"freight","args":["far-west","road"]}
{"path":"freight.mjs","function":"freight","args":["central","next-air"]}
JSON
compare "$node_image" 1 --proposals-dir "$work/choices" --explore
jq -e '.policy == "proposals+explore" and .proposed_compared == 2
    and .exploration_changes == 1 and .verified_proposed_replays == 0' "$work/report"

repo="$work/go"
git init -q "$repo"
cat >"$repo/notify.go" <<'GO'
package notify
func Events() <-chan string {
    events := make(chan string, 1)
    events <- "ready"
    close(events)
    return events
}
func Export(write func(int)) int {
    write(7)
    return 1
}
GO
base=$(commit_fixture 'Send event 7')
sed -i 's/write(7)/write(8)/;s/"ready"/"sent"/' "$repo/notify.go"
head=$(commit_fixture 'Send event 8')
compare "$go_image" 2 --go-import example.org/team/notify

# A complete caller result is useful evidence even when a zero-value
# receiver cannot be compared. Entry must not erase the uncovered target.
repo="$work/invoice"
git init -q "$repo"
cat >"$repo/invoice.go" <<'GO'
package invoice
type rates struct { factor *int }
func (r *rates) quote(n int) int {
    return *r.factor * n
}
func Charge(n int) int {
    v := 2
    r := &rates{factor:&v}
    return r.quote(n)
}
GO
base=$(commit_fixture 'Calculate charge')
sed -i 's/return \*r.factor \* n/return n * *r.factor/' "$repo/invoice.go"
head=$(commit_fixture 'Reorder factors')
code=0
(cd "$repo" && "$binary" prove --base "$base" --head "$head" \
    --sandbox "$go_image" --explore --go-import example.org/team/invoice --json) >"$work/trace" || code=$?
test "$code" -eq 2
jq -e '.status == "partial" and (.coverage | any(.function == "rates.quote"
    and .compared == 0 and .entered_via.function == "Charge"))' "$work/trace"
