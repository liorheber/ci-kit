#!/usr/bin/env bash
# End-to-end checks against the compiled ci-kit binary.
set -euo pipefail

# This suite uses local fixtures only, including its simulated decision server.
unset JEV_API_KEY TYPESAFE_API_KEY AI_GATEWAY_API_KEY OPENAI_API_KEY ANTHROPIC_API_KEY
unset JEV_BASE_URL CI_KIT_BASE_URL JEV_PROVIDER CI_KIT_PROVIDER

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
BIN="${CI_KIT_BIN:-$ROOT/ci-kit}"
if [[ ! -x "$BIN" ]]; then
  (cd "$ROOT" && go build -o "$BIN" ./cmd/ci-kit)
fi

fail() { echo "e2e: $*" >&2; exit 1; }
ms() { python3 - <<'PY'
import time
print(int(time.time() * 1000))
PY
}

WORK="$(mktemp -d)"
trap 'rm -rf "$WORK"' EXIT

echo "== version / schema / init =="
"$BIN" version >/dev/null
"$BIN" version --json | grep -q '"name":"ci-kit"'
"$BIN" schema jev-lint | grep -q '"command": "jev-lint"'
"$BIN" schema visual-diff | grep -q 'diff_pixels'
"$BIN" schema ci-doctor | grep -q 'decision'
printf '%s\n' '##[error]HTTP 503 Service Unavailable' > "$WORK/step.log"
status=0
"$BIN" ci-doctor --json --log "$WORK/step.log" > "$WORK/diagnosis.json" || status=$?
[[ "$status" == 1 ]] || fail "ci-doctor expected findings"
python3 - "$WORK/diagnosis.json" <<'PYTHON'
import json, sys
with open(sys.argv[1]) as f:
    report = json.load(f)
assert report["decision"] == "rerun" and report["action"] == "none"
PYTHON
INITDIR="$WORK/init"
mkdir -p "$INITDIR"
OPENAI_API_KEY=local-only-fixture "$BIN" init --cwd "$INITDIR" --ai --dry-run --json > "$WORK/plan.json"
python3 - "$WORK/plan.json" "$INITDIR" <<'PYTHON'
import json, pathlib, sys
raw = pathlib.Path(sys.argv[1]).read_text()
plan = json.loads(raw)
assert not list(pathlib.Path(sys.argv[2]).iterdir())
assert plan["dry_run"] and plan["wrote"] == [] and "local-only-fixture" not in raw
assert plan["local_providers"] == {"lint": "openai", "advice": "openai", "scoring": ""}
assert [f["action"] for f in plan["files"]] == ["create", "create"]
assert "secrets.OPENAI_API_KEY" in plan["files"][1]["preview"]
PYTHON
"$BIN" init --cwd "$INITDIR" --json | grep -q '"ok":true'
test -f "$INITDIR/.ci-kit.yml"
"$BIN" schema config > "$WORK/ci-kit.schema.json"
"$BIN" lint --cwd "$INITDIR" --validate-config --json > "$WORK/valid.json"
python3 - "$WORK" <<'PYTHON'
import json, pathlib, sys
work = pathlib.Path(sys.argv[1])
schema = json.loads((work / "ci-kit.schema.json").read_text())
assert (work / "init/.ci-kit.yml").read_text().startswith("# yaml-language-server: $schema=" + schema["$id"])
assert json.loads((work / "valid.json").read_text())["valid"]
PYTHON
cmp "$ROOT/internal/initcmd/templates/ci-kit.yml" "$INITDIR/.github/workflows/ci-kit.yml"
"$BIN" init --cwd "$INITDIR" --ai --json > "$WORK/upgrade.json"
cmp "$ROOT/internal/initcmd/templates/ci-kit-ai.yml" "$INITDIR/.github/workflows/ci-kit.yml"
"$BIN" init --cwd "$INITDIR" --offline --json > "$WORK/offline.json"
cmp "$ROOT/internal/initcmd/templates/ci-kit.yml" "$INITDIR/.github/workflows/ci-kit.yml"

echo "== dependency license policy =="
"$BIN" schema license | grep -q 'dependencies\[\].checks'
licenses="$WORK/licenses"
mkdir -p "$licenses"
cat > "$licenses/package-lock.json" <<'JSON'
{"lockfileVersion":3,"packages":{"":{"dependencies":{"font":"2.0.0"}},"node_modules/font":{"version":"2.0.0","license":"LicenseRef-Private"}}}
JSON
echo 'license: {deny: [LicenseRef-Private]}' > "$licenses/.ci-kit.yml"
status=0
"$BIN" license --cwd "$licenses" --offline --json > "$WORK/blocked.json" || status=$?
[[ "$status" == 1 ]] || fail "license expected a policy block"
python3 - "$WORK/blocked.json" <<'PYTHON'
import json, sys
with open(sys.argv[1]) as f:
    report = json.load(f)
assert report["summary"]["blocked"] == 1
assert report["dependencies"][0]["name"] == "font"
assert report["decision"]["requests"] == 0
PYTHON
echo 'license: {allow: [LicenseRef-Private]}' > "$licenses/.ci-kit.yml"
"$BIN" license --cwd "$licenses" --offline --strict --json > "$WORK/approved.json"

echo "== fixture repo =="
REPO="$WORK/repo"
mkdir -p "$REPO/src/ui" "$REPO/src/api" "$REPO/src/auth" "$REPO/migrations" "$REPO/storybook-base" "$REPO/storybook-head"
cd "$REPO"
git init -q
git config user.email dev@example.test
git config user.name Dev
echo "module example" > go.mod
cat > src/ui/Button.tsx <<'EOF'
export function Button() { return null }
EOF
cat > src/ui/Button.stories.tsx <<'EOF'
import { Button } from './Button'
export default { title: 'Button' }
EOF
cat > src/ui/Card.tsx <<'EOF'
export function Card() { return null }
EOF
cat > src/ui/Card.stories.tsx <<'EOF'
import { Card } from './Card'
export default { title: 'Card' }
EOF
cat > src/auth/session.go <<'EOF'
package auth
func Session() {}
EOF
cat > src/api/handler.go <<'EOF'
package api
import "example/src/auth"
func Handle() { auth.Session() }
EOF
cat > storybook-base/index.json <<'EOF'
{"entries":{
  "button--primary":{"type":"story","id":"button--primary","title":"Button","name":"Primary","importPath":"./src/ui/Button.stories.tsx"},
  "card--default":{"type":"story","id":"card--default","title":"Card","name":"Default","importPath":"./src/ui/Card.stories.tsx"}
}}
EOF
cp storybook-base/index.json storybook-head/index.json
cat > storybook-base/iframe.html <<'EOF'
<!doctype html><html><body style="margin:0;background:#2244aa;color:#fff;font:32px sans-serif">base</body></html>
EOF
cat > storybook-head/iframe.html <<'EOF'
<!doctype html><html><body style="margin:0;background:#aa2244;color:#fff;font:32px sans-serif">head</body></html>
EOF
cat > .ci-kit.yml <<'EOF'
version: 1
forbidden:
  - id: no-moment
    pattern: "from ['\"]moment['\"]"
    message: Use a maintained date library instead of moment.
    paths: ["**/*.{ts,tsx,js,jsx}"]
layers:
  - name: ui
    paths: ["src/ui/**"]
    cannot_import: ["src/db/**"]
    message: UI modules cannot import the database layer.
jev:
  rules:
    - id: swallowed-errors
      type: noul
      instructions: Does this change swallow errors silently?
      message: This change appears to swallow errors silently.
      fail_threshold: 0.85
      warn_threshold: 0.65
EOF
git add .
git commit -qm base
git branch -M main
git checkout -qb feature
cat > src/ui/Button.tsx <<'EOF'
import moment from "moment"
export function Button() { return moment }
EOF
cat > src/auth/session.go <<'EOF'
package auth
func Session() { panic("expired") }
EOF
cat > migrations/001.sql <<'EOF'
alter table users add column expires_at timestamptz;
EOF
git add .
git commit -qm "fix: expire sessions

Fixes #42"

echo "== pr-brief =="
START=$(ms)
set +e
BRIEF_JSON="$("$BIN" pr-brief --cwd "$REPO" --base main --head HEAD --json --title "fix: expire sessions" --body "Fixes #42")"
BRIEF_CODE=$?
set -e
END=$(ms)
echo "pr-brief_ms=$((END-START)) exit=$BRIEF_CODE"
[[ "$BRIEF_CODE" -eq 0 ]] || fail "pr-brief exit $BRIEF_CODE"
echo "$BRIEF_JSON" | grep -q 'Why this happened'
echo "$BRIEF_JSON" | grep -q "How it's happening"
echo "$BRIEF_JSON" | grep -q '"classification":"bugfix"'
echo "$BRIEF_JSON" | grep -q 'src/api/handler.go'
echo "$BRIEF_JSON" | grep -vq $'\033'

echo "== lint policy trace =="
rc=0
"$BIN" lint --cwd "$REPO" --base main --offline --explain --json > "$WORK/lint.json" || rc=$?
[[ "$rc" == 1 ]] || fail "expected lint findings"
python3 - "$WORK/lint.json" <<'PYTHON'
import json, sys
with open(sys.argv[1]) as f:
    report = json.load(f)
assert report["command"] == "lint"
assert report["decision"]["skip_reason"] == "offline"
assert any(t["rule_id"] == "no-moment" and t["status"] == "matched" for t in report["trace"])
assert any(f["evidence"] and f["remediation"] for f in report["findings"])
PYTHON

echo "== jev-lint deterministic =="
START=$(ms)
set +e
LINT_JSON="$("$BIN" jev-lint --cwd "$REPO" --base main --head HEAD --json)"
LINT_CODE=$?
set -e
END=$(ms)
echo "jev-lint_ms=$((END-START)) exit=$LINT_CODE"
[[ "$LINT_CODE" -eq 1 ]] || fail "jev-lint expected exit 1, got $LINT_CODE"
echo "$LINT_JSON" | grep -q '"rule_id":"no-moment"'
echo "$LINT_JSON" | grep -q '"jev_skipped":true'
echo "$LINT_JSON" | grep -vq $'\033'

echo "== jev-lint mocked systemone =="
MOCK_PORT=18765
python3 - <<PY &
from http.server import BaseHTTPRequestHandler, HTTPServer
import json
class H(BaseHTTPRequestHandler):
    def do_POST(self):
        length = int(self.headers.get("Content-Length", "0"))
        body = json.loads(self.rfile.read(length) or b"{}")
        assert self.path == "/v1/systemone", self.path
        assert "swallowed-errors" in body.get("questions", {})
        answers = {"swallowed-errors": {"type": "noul", "noul": 0.91}}
        payload = json.dumps({"model": "jev-latest", "answers": answers}).encode()
        self.send_response(200)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(payload)))
        self.end_headers()
        self.wfile.write(payload)
    def log_message(self, *args):
        pass
HTTPServer(("127.0.0.1", $MOCK_PORT), H).handle_request()
PY
MOCK_PID=$!
sleep 0.2
START=$(ms)
set +e
JEV_JSON="$(JEV_API_KEY=test-key "$BIN" jev-lint --cwd "$REPO" --base main --head HEAD --json --base-url "http://127.0.0.1:${MOCK_PORT}")"
JEV_CODE=$?
set -e
END=$(ms)
wait "$MOCK_PID" || true
echo "jev-lint-mock_ms=$((END-START)) exit=$JEV_CODE"
[[ "$JEV_CODE" -eq 1 ]] || fail "mocked jev-lint expected exit 1, got $JEV_CODE"
echo "$JEV_JSON" | grep -q '"rule_id":"swallowed-errors"'
echo "$JEV_JSON" | grep -q '"jev_skipped":false'
echo "$JEV_JSON" | grep -q '"jev_requests":1'

echo "== visual-diff story scoping =="
START=$(ms)
SCOPE_JSON="$("$BIN" visual-diff --cwd "$REPO" --base main --head HEAD --dry-run --json --storybook-index storybook-head/index.json --fail-on-no-targets=false)"
END=$(ms)
echo "visual-diff-scope_ms=$((END-START))"
echo "$SCOPE_JSON" | grep -q 'button--primary'
echo "$SCOPE_JSON" | grep -vq 'card--default'

echo "== visual-diff png pair =="
python3 - "$WORK" <<'PY'
import struct, zlib, pathlib, sys
work = sys.argv[1]
def chunk(tag, data):
    return struct.pack(">I", len(data)) + tag + data + struct.pack(">I", zlib.crc32(tag + data) & 0xffffffff)
def write_png(path, rgb, spot=None):
    w = h = 8
    raw = b""
    for y in range(h):
        raw += b"\x00"
        for x in range(w):
            raw += bytes(spot if spot and x == 2 and y == 3 else rgb)
    ihdr = struct.pack(">IIBBBBB", w, h, 8, 2, 0, 0, 0)
    pathlib.Path(path).write_bytes(b"\x89PNG\r\n\x1a\n" + chunk(b"IHDR", ihdr) + chunk(b"IDAT", zlib.compress(raw)) + chunk(b"IEND", b""))
write_png(f"{work}/base.png", (20, 40, 80))
write_png(f"{work}/same.png", (20, 40, 80))
write_png(f"{work}/head.png", (20, 40, 80), (255, 0, 0))
PY
START=$(ms)
set +e
SAME_JSON="$("$BIN" visual-diff --base-png "$WORK/base.png" --head-png "$WORK/same.png" --output-dir "$WORK/vd-same" --json)"
SAME_CODE=$?
set -e
END=$(ms)
echo "visual-diff-identical_ms=$((END-START)) exit=$SAME_CODE"
[[ "$SAME_CODE" -eq 0 ]] || fail "identical png expected exit 0"
echo "$SAME_JSON" | grep -q '"diff_pixels":0'

START=$(ms)
set +e
DIFF_JSON="$("$BIN" visual-diff --base-png "$WORK/base.png" --head-png "$WORK/head.png" --output-dir "$WORK/vd-diff" --json --include-aa)"
DIFF_CODE=$?
set -e
END=$(ms)
echo "visual-diff-changed_ms=$((END-START)) exit=$DIFF_CODE"
[[ "$DIFF_CODE" -eq 1 ]] || fail "changed png expected exit 1, got $DIFF_CODE"
echo "$DIFF_JSON" | grep -q '"status":"fail"'
test -f "$WORK/vd-diff/pair.diff.png"

echo "== visual-diff chrome capture =="
if command -v google-chrome >/dev/null || command -v google-chrome-stable >/dev/null || [[ -x /opt/google/chrome/chrome ]]; then
  START=$(ms)
  set +e
  CAP_JSON="$("$BIN" visual-diff --cwd "$REPO" --base main --head HEAD --json --base-dir storybook-base --head-dir storybook-head --storybook-index storybook-head/index.json --output-dir "$WORK/vd-chrome" --wait-ms 50 --viewport-width 320 --viewport-height 200)"
  CAP_CODE=$?
  set -e
  END=$(ms)
  echo "visual-diff-chrome_ms=$((END-START)) exit=$CAP_CODE"
  [[ "$CAP_CODE" -eq 1 ]] || fail "chrome visual-diff expected exit 1 for changed pages, got $CAP_CODE"
  echo "$CAP_JSON" | grep -q 'button--primary'
  echo "$CAP_JSON" | grep -vq 'card--default'
  test -f "$WORK/vd-chrome/button--primary.diff.png"
else
  echo "visual-diff-chrome skipped: Chrome not installed"
fi

echo "== new tests on the old code =="
"$BIN" schema test-check | grep -q 'tests\[\].verdict'
checks="$WORK/test-check"
mkdir -p "$checks"
(
  cd "$checks"
  git init -q -b main
  git config user.name CI
  git config user.email test@example.org
  printf 'module example.org/shop\n\ngo 1.22\n' > go.mod
  printf 'package shop\n\nfunc Price(n int) int { return n }\n' > price.go
  git add .
  git commit -qm base
  printf 'package shop\n\nfunc Price(n int) int {\n\tif n >= 20 {\n\t\treturn n - 2\n\t}\n\treturn n\n}\n\nfunc Fee() int { return 1 }\n' > price.go
  cat > price_test.go <<'GO'
package shop

import "testing"

func TestLargeOrder(t *testing.T) {
	if got := Price(20); got != 18 {
		t.Fatalf("got %d, want 18", got)
	}
}

func TestSmallOrder(t *testing.T) {
	if Price(5) != 5 {
		t.Fatal("changed")
	}
}
GO
  printf 'package shop\n\nimport "testing"\n\nfunc TestFee(t *testing.T) {\n\tif Fee() != 1 {\n\t\tt.Fatal("fee")\n\t}\n}\n' > fee_test.go
  git add .
  git commit -qm 'Discount large orders'
)
"$BIN" test-check --cwd "$checks" --base HEAD~1 --dry-run --json > "$WORK/preview.json"
status=0
"$BIN" test-check --cwd "$checks" --base HEAD~1 --strict --json > "$WORK/checked.json" || status=$?
[[ "$status" == 1 ]] || fail "test-check expected a strict finding"
[[ -z "$(git -C "$checks" status --porcelain)" ]] || fail "test-check changed the checkout"
python3 - "$WORK" <<'PYTHON'
import json, pathlib, sys
root = pathlib.Path(sys.argv[1])
preview, checked = (json.loads((root / name).read_text()) for name in ("preview.json", "checked.json"))
assert preview["status"] == "preview" and len(preview["tests"]) == 3
assert {t["name"]: t["verdict"] for t in checked["tests"]} == {
    "TestLargeOrder": "fails_before", "TestSmallOrder": "passes_before", "TestFee": "not_comparable"}
assert "got 20, want 18" in next(t for t in checked["tests"] if t["name"] == "TestLargeOrder")["before"]["message"]
PYTHON

echo "== exit 2 =="
set +e
"$BIN" pr-brief --cwd "$REPO" --base does-not-exist --json >/dev/null 2>"$WORK/err.json"
ERR=$?
set -e
[[ "$ERR" -eq 2 ]] || fail "expected exit 2, got $ERR"

echo "== Release review, blocked draft and verified override =="
"$BIN" schema release > "$WORK/release-schema.json"
(
  mkdir "$WORK/release"
  cd "$WORK/release"
  git init -q -b main
  git config user.name CI
  git config user.email test@example.org
  echo 'const SESSION_DAYS = 30' > auth.js
  git add .
  git commit -qm initial
  git tag v1.0.0
  echo 'const SESSION_DAYS = 7' > auth.js
  git commit -qam 'refactor: simplify authentication (#184)'
  release_rc=0
  GITHUB_OUTPUT="$WORK/outputs" GITHUB_STEP_SUMMARY="$WORK/summary" "$BIN" release --check --summary --json > "$WORK/blocked.json" || release_rc=$?
  [[ "$release_rc" == 1 ]] || fail "missing migration must block"
  grep -q '^ready=false$' "$WORK/outputs"
  grep -q 'Missing migration guidance' "$WORK/summary"
  "$BIN" release --check --json --audience customers --migration "$(git rev-parse HEAD)=Sign in again after your session expires." > "$WORK/ready.json"
  python3 - "$WORK" <<'PYTHON'
import json, sys, pathlib
root = pathlib.Path(sys.argv[1])
blocked, ready, schema = (json.loads((root / (file+'.json')).read_text()) for file in ('blocked','ready','release-schema'))
assert blocked['command'] == ready['command'] == schema['command'] == 'release'
assert len(blocked['quality']['blockers']) == 1 and not blocked['ok']
assert blocked['changes'][0]['evidence'][0]['line'] == 1
assert ready['ok'] and ready['quality']['ready'] and ready['actions'] == []
assert '30 days to 7 days' in ready['notes'] and 'Sign in again' in ready['notes']
assert '#184' not in ready['notes'] and 'Draft' not in ready['notes']
PYTHON
)
echo "e2e ok"
