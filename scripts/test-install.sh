#!/usr/bin/env bash
# Offline regression tests for checksum verification, trusted source-root
# resolution, and release selection in scripts/install.sh and scripts/action-install.sh.
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
RUN_DIR="$(mktemp -d)"
trap 'rm -rf "$RUN_DIR"' EXIT

fail() {
  echo "test-install: $*" >&2
  exit 1
}

os=$(uname -s | tr '[:upper:]' '[:lower:]')
arch=$(uname -m)
case "$arch" in
  x86_64|amd64) arch=amd64 ;;
  aarch64|arm64) arch=arm64 ;;
esac
asset="ci-kit_${os}_${arch}"

sha256_file() {
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum "$1" | awk '{print $1}'
  else
    shasum -a 256 "$1" | awk '{print $1}'
  fi
}

make_curl_shim() {
  local fakebin="$1"
  local payload="$2"
  local checksums_mode="$3" # "mismatch", "match", "missing", "missing_entry", "fail_binary"
  local expected_tag="${4:-v0.1.0}"

  mkdir -p "$fakebin"
  cat > "$fakebin/curl" <<EOF
#!/usr/bin/env bash
set -euo pipefail
out=""
url=""
head_only=0
write_out=""
while [[ \$# -gt 0 ]]; do
  case "\$1" in
    -o) out="\$2"; shift 2 ;;
    -w) write_out="\$2"; shift 2 ;;
    -I) head_only=1; shift ;;
    -*)
      if [[ "\$1" == *I* ]]; then
        head_only=1
      fi
      shift
      ;;
    *) url="\$1"; shift ;;
  esac
done

if [[ "\$head_only" -eq 1 && "\$url" == */releases/latest ]]; then
  printf 'https://github.com/liorheber/ci-kit/releases/tag/${expected_tag}'
  exit 0
fi

if [[ "\$url" != */releases/download/${expected_tag}/* ]]; then
  echo "unexpected asset URL: \$url" >&2
  exit 22
fi

if [[ "\$url" == */checksums.txt ]]; then
  case "${checksums_mode}" in
    mismatch)
      printf '0000000000000000000000000000000000000000000000000000000000000000  ${asset}\n' > "\$out"
      exit 0
      ;;
    match)
      digest="\$(cat "${RUN_DIR}/good.sha256")"
      printf '%s  %s\n' "\$digest" "${asset}" > "\$out"
      exit 0
      ;;
    missing)
      exit 22
      ;;
    missing_entry)
      printf '0000000000000000000000000000000000000000000000000000000000000000  ci-kit_other_arch\n' > "\$out"
      exit 0
      ;;
  esac
fi

if [[ "${checksums_mode}" == "fail_binary" ]]; then
  exit 22
fi

cp "${payload}" "\$out"
EOF
  chmod +x "$fakebin/curl"
}

# Create a tampered payload that writes a canary file if executed.
CANARY="$RUN_DIR/canary-executed"
TAMPERED="$RUN_DIR/tampered-bin"
cat > "$TAMPERED" <<EOF
#!/bin/sh
echo "EXECUTED" > "$CANARY"
echo "tampered 0.0.0"
EOF

# Create a valid payload for positive verification.
GOOD_BIN="$RUN_DIR/good-bin"
cat > "$GOOD_BIN" <<'EOF'
#!/bin/sh
echo "ci-kit test-verified"
EOF
sha256_file "$GOOD_BIN" > "$RUN_DIR/good.sha256"

echo "== 1. Mismatched checksum rejects tampered binary =="
FAKEBIN="$RUN_DIR/fakebin-mismatch"
make_curl_shim "$FAKEBIN" "$TAMPERED" "mismatch"

if CI_KIT_VERSION=v0.1.0 CI_KIT_INSTALL_DIR="$RUN_DIR/install-mismatch" \
  PATH="$FAKEBIN:$PATH" sh "$ROOT/scripts/install.sh" >/dev/null 2>&1; then
  fail "install.sh unexpectedly succeeded on mismatched checksum"
fi
[[ ! -e "$CANARY" ]] || fail "install.sh executed tampered binary"
[[ ! -e "$RUN_DIR/install-mismatch/ci-kit" ]] || fail "install.sh left tampered binary in install dir"

set +e
ACTION_OUT=$(cd "$ROOT" && CI_KIT_VERSION=v0.1.0 PATH="$FAKEBIN:$PATH" \
  bash "$ROOT/scripts/action-install.sh" "$RUN_DIR/action-mismatch" 2>/dev/null)
ACTION_RC=$?
set -e
[[ "$ACTION_RC" -ne 0 ]] || fail "action-install.sh unexpectedly succeeded on mismatched checksum"
[[ -z "$ACTION_OUT" ]] || fail "action-install.sh returned output on mismatched checksum: $ACTION_OUT"
[[ ! -e "$RUN_DIR/action-mismatch/ci-kit" ]] || fail "action-install.sh left binary in dest dir"

echo "== 2. Missing checksums.txt aborts both scripts =="
FAKEBIN_MISSING="$RUN_DIR/fakebin-missing"
make_curl_shim "$FAKEBIN_MISSING" "$TAMPERED" "missing"

if CI_KIT_VERSION=v0.1.0 CI_KIT_INSTALL_DIR="$RUN_DIR/install-missing" \
  PATH="$FAKEBIN_MISSING:$PATH" sh "$ROOT/scripts/install.sh" >/dev/null 2>&1; then
  fail "install.sh unexpectedly succeeded when checksums.txt was missing"
fi
[[ ! -e "$CANARY" ]] || fail "install.sh executed binary when checksums.txt was missing"

if (cd "$ROOT" && CI_KIT_VERSION=v0.1.0 PATH="$FAKEBIN_MISSING:$PATH" \
  bash "$ROOT/scripts/action-install.sh" "$RUN_DIR/action-missing" >/dev/null 2>&1); then
  fail "action-install.sh unexpectedly succeeded when checksums.txt was missing"
fi
[[ ! -e "$RUN_DIR/action-missing/ci-kit" ]] || fail "action-install.sh installed binary when checksums.txt was missing"

echo "== 3. Missing target entry in checksums.txt aborts both scripts =="
FAKEBIN_NOENTRY="$RUN_DIR/fakebin-noentry"
make_curl_shim "$FAKEBIN_NOENTRY" "$TAMPERED" "missing_entry"

if CI_KIT_VERSION=v0.1.0 CI_KIT_INSTALL_DIR="$RUN_DIR/install-noentry" \
  PATH="$FAKEBIN_NOENTRY:$PATH" sh "$ROOT/scripts/install.sh" >/dev/null 2>&1; then
  fail "install.sh unexpectedly succeeded when asset entry was missing"
fi
if (cd "$ROOT" && CI_KIT_VERSION=v0.1.0 PATH="$FAKEBIN_NOENTRY:$PATH" \
  bash "$ROOT/scripts/action-install.sh" "$RUN_DIR/action-noentry" >/dev/null 2>&1); then
  fail "action-install.sh unexpectedly succeeded when asset entry was missing"
fi

echo "== 4. Matching checksum succeeds for pinned version and latest =="
FAKEBIN_MATCH="$RUN_DIR/fakebin-match"
make_curl_shim "$FAKEBIN_MATCH" "$GOOD_BIN" "match" "v0.1.0"

INSTALL_OUT=$(CI_KIT_VERSION=latest CI_KIT_INSTALL_DIR="$RUN_DIR/install-ok" \
  PATH="$FAKEBIN_MATCH:$PATH" sh "$ROOT/scripts/install.sh")
echo "$INSTALL_OUT" | grep -q "ci-kit test-verified" || fail "install.sh did not run verified binary"
[[ -x "$RUN_DIR/install-ok/ci-kit" ]] || fail "install.sh did not install executable"

ACTION_OK=$(CI_KIT_VERSION=v0.1.0 PATH="$FAKEBIN_MATCH:$PATH" \
  bash "$ROOT/scripts/action-install.sh" "$RUN_DIR/action-ok")
[[ "$ACTION_OK" == "$RUN_DIR/action-ok/ci-kit" ]] || fail "action-install.sh returned unexpected path: $ACTION_OK"
[[ -x "$ACTION_OK" ]] || fail "action-install.sh did not install executable"

# A release action must work with no usable Go compiler. A caller ref is irrelevant.
printf '#!/bin/sh\nexit 123\n' > "$FAKEBIN_MATCH/go"
chmod +x "$FAKEBIN_MATCH/go"
for ref in v1.2.3 v1.2.3-rc.1; do
  make_curl_shim "$FAKEBIN_MATCH" "$GOOD_BIN" match "$ref"
  chosen=$(CI_KIT_ACTION_REF="$ref" GITHUB_REF=refs/tags/v9.9.9 PATH="$FAKEBIN_MATCH:$PATH" \
    bash "$ROOT/scripts/action-install.sh" "$RUN_DIR/action-$ref")
  cmp "$chosen" "$GOOD_BIN" || fail "different executable for $ref"
done
chosen=$(CI_KIT_ACTION_REF=v1.0.0 CI_KIT_VERSION=v1.2.3-rc.1 PATH="$FAKEBIN_MATCH:$PATH" \
  bash "$ROOT/scripts/action-install.sh" "$RUN_DIR/action-override")
cmp "$chosen" "$GOOD_BIN" || fail "explicit version lost to action ref"

echo "== Windows Git Bash selects native .exe assets =="
for cpu in AMD64 ARM64; do
  fakewin="$RUN_DIR/fake-win-$cpu"
  (asset="ci-kit_windows_$(echo "$cpu" | tr '[:upper:]' '[:lower:]').exe"
   make_curl_shim "$fakewin" "$GOOD_BIN" match v1.2.3)
  printf '#!/bin/sh\necho MINGW64_NT-10.0\n' > "$fakewin/uname"
  chmod +x "$fakewin/uname"
  export PROCESSOR_ARCHITEW6432="$cpu"
  winbin=$(CI_KIT_ACTION_REF=v1.2.3 PATH="$fakewin:$PATH" bash "$ROOT/scripts/action-install.sh" "$RUN_DIR/action win-$cpu")
  [[ "$winbin" == "$RUN_DIR/action win-$cpu/ci-kit.exe" ]] || fail "expected Windows executable"
  cmp "$winbin" "$GOOD_BIN" || fail "unexpected Windows binary"
  PATH="$fakewin:$PATH" CI_KIT_VERSION=v1.2.3 CI_KIT_INSTALL_DIR="$RUN_DIR/manual win-$cpu" sh "$ROOT/scripts/install.sh" >/dev/null
  cmp "$RUN_DIR/manual win-$cpu/ci-kit.exe" "$GOOD_BIN" || fail "unexpected Windows install"
  unset PROCESSOR_ARCHITEW6432
done

echo "== 5. action-install.sh builds from ci-kit source root and never from the caller workspace =="
EMPTY_DIR="$RUN_DIR/no-gomod"
mkdir -p "$EMPTY_DIR"
UNTRUSTED_DIR="$RUN_DIR/untrusted-workspace"
mkdir -p "$UNTRUSTED_DIR/cmd/ci-kit"
cat > "$UNTRUSTED_DIR/go.mod" <<'EOF'
module example.com/untrusted

go 1.22
EOF
UNTRUSTED_CANARY="$RUN_DIR/untrusted-built"
cat > "$UNTRUSTED_DIR/cmd/ci-kit/main.go" <<EOF
package main

import "os"

func main() {
	_ = os.WriteFile("$UNTRUSTED_CANARY", []byte("UNTRUSTED_WORKSPACE_CODE_BUILT\n"), 0o644)
}
EOF

FAKEBIN_GO="$RUN_DIR/fakebin-go"
make_curl_shim "$FAKEBIN_GO" "$GOOD_BIN" "fail_binary"
GO_LOG="$RUN_DIR/go-calls.log"
cat > "$FAKEBIN_GO/go" <<EOF
#!/usr/bin/env bash
set -euo pipefail
{
  printf 'PWD=%s\n' "\$(pwd)"
  printf 'ARGS=%s\n' "\$*"
} >> "$GO_LOG"
if [[ "\${1:-}" == "build" ]]; then
  out=""
  shift
  while [[ \$# -gt 0 ]]; do
    case "\$1" in
      -o) out="\$2"; shift 2 ;;
      *) shift ;;
    esac
  done
  if [[ -z "\$out" ]]; then
    echo "fake go: build missing -o" >&2
    exit 1
  fi
  mkdir -p "\$(dirname "\$out")"
  cp "$GOOD_BIN" "\$out"
  chmod +x "\$out"
  exit 0
fi
if [[ "\${1:-}" == "install" ]]; then
  mkdir -p "\${GOBIN:-.}"
  cp "$GOOD_BIN" "\${GOBIN}/ci-kit"
  chmod +x "\${GOBIN}/ci-kit"
  exit 0
fi
echo "fake go: unexpected invocation: \$*" >&2
exit 1
EOF
chmod +x "$FAKEBIN_GO/go"

# Running the real script from a caller cwd with no go.mod must build ci-kit's own
# source root (resolved from the script path), not attempt go install @latest.
rm -f "$GO_LOG"
ACTION_SOURCE=$(cd "$EMPTY_DIR" && CI_KIT_ACTION_REF=main PATH="$FAKEBIN_GO:$PATH" \
  bash "$ROOT/scripts/action-install.sh" "$RUN_DIR/action-source")
[[ -x "$ACTION_SOURCE" ]] || fail "action-install.sh did not build from ci-kit source root"
[[ "$ACTION_SOURCE" == "$RUN_DIR/action-source/ci-kit" ]] || \
  fail "action-install.sh returned unexpected path: $ACTION_SOURCE"
grep -q '^ARGS=build -o '"$RUN_DIR"'/action-source/ci-kit ./cmd/ci-kit$' "$GO_LOG" || \
  fail "expected go build from ci-kit source, got: $(cat "$GO_LOG")"
grep -q "^PWD=$ROOT$" "$GO_LOG" || \
  fail "go build did not run in ci-kit source root: $(cat "$GO_LOG")"
if grep -q 'install ' "$GO_LOG"; then
  fail "action-install.sh used go install while local source was available: $(cat "$GO_LOG")"
fi

# Caller workspace with its own go.mod / cmd/ci-kit must never be built.
rm -f "$GO_LOG" "$UNTRUSTED_CANARY"
ACTION_UNTRUSTED=$(cd "$UNTRUSTED_DIR" && PATH="$FAKEBIN_GO:$PATH" \
  bash "$ROOT/scripts/action-install.sh" "$RUN_DIR/action-untrusted")
[[ -x "$ACTION_UNTRUSTED" ]] || fail "action-install.sh failed when caller workspace was untrusted"
grep -q "^PWD=$ROOT$" "$GO_LOG" || \
  fail "untrusted workspace caused go to run outside ci-kit source root: $(cat "$GO_LOG")"
if grep -q "^PWD=$UNTRUSTED_DIR$" "$GO_LOG"; then
  fail "action-install.sh built from the caller workspace: $(cat "$GO_LOG")"
fi
[[ ! -e "$UNTRUSTED_CANARY" ]] || fail "untrusted workspace code was built"

echo "== 6. Copied action-install.sh outside the repo rejects untrusted workspaces =="
ISOLATED_ROOT="$RUN_DIR/isolated-action"
mkdir -p "$ISOLATED_ROOT/scripts"
cp "$ROOT/scripts/action-install.sh" "$ISOLATED_ROOT/scripts/action-install.sh"
chmod +x "$ISOLATED_ROOT/scripts/action-install.sh"

# Without a trusted source root or CI_KIT_VERSION, must fail and never call go.
rm -f "$GO_LOG"
if (cd "$UNTRUSTED_DIR" && PATH="$FAKEBIN_GO:$PATH" \
  bash "$ISOLATED_ROOT/scripts/action-install.sh" "$RUN_DIR/action-unpinned" >/dev/null 2>&1); then
  fail "copied action-install.sh unexpectedly succeeded without pinned version or trusted source"
fi
[[ ! -e "$GO_LOG" ]] || fail "copied action-install.sh invoked go without pinned version: $(cat "$GO_LOG")"
[[ ! -e "$UNTRUSTED_CANARY" ]] || fail "copied action-install.sh built untrusted workspace code"
[[ ! -e "$RUN_DIR/action-unpinned/ci-kit" ]] || fail "copied action-install.sh left a binary after unpinned failure"

# Lookalike sibling module next to a copied script must not be treated as ci-kit source.
printf 'module github.com/liorheber/ci-kit-evil\n\ngo 1.22\n' > "$ISOLATED_ROOT/go.mod"
rm -f "$GO_LOG"
if (cd "$EMPTY_DIR" && PATH="$FAKEBIN_GO:$PATH" \
  bash "$ISOLATED_ROOT/scripts/action-install.sh" "$RUN_DIR/action-lookalike" >/dev/null 2>&1); then
  fail "copied action-install.sh built a lookalike sibling module"
fi
[[ ! -e "$GO_LOG" ]] || fail "lookalike sibling module invoked go: $(cat "$GO_LOG")"
rm -f "$ISOLATED_ROOT/go.mod"

echo "== 7. Missing release binaries never fall back to source =="
rm -f "$GO_LOG"
if CI_KIT_ACTION_REF=v0.1.0 PATH="$FAKEBIN_GO:$PATH" \
  bash "$ROOT/scripts/action-install.sh" "$RUN_DIR/action-missing-bin" >/dev/null 2>&1; then
  fail "unavailable release silently fell back to Go"
fi
[[ ! -e "$GO_LOG" ]] || fail "missing release invoked go"
CI_KIT_ACTION_REF=v0.1.0 CI_KIT_VERSION=source PATH="$FAKEBIN_GO:$PATH" \
  bash "$ROOT/scripts/action-install.sh" "$RUN_DIR/action-force-source" >/dev/null
[[ -x "$RUN_DIR/action-force-source/ci-kit" ]] || fail "explicit source override failed"

echo "test-install ok"
