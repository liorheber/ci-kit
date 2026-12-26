#!/usr/bin/env bash
# Offline regression tests for checksum verification and pinned fallback in
# scripts/install.sh and scripts/action-install.sh.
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

echo "== 5. action-install.sh rejects unpinned go install fallback and pins when CI_KIT_VERSION is set =="
EMPTY_DIR="$RUN_DIR/no-gomod"
mkdir -p "$EMPTY_DIR/scripts"
ISOLATED_ACTION_INSTALL="$EMPTY_DIR/scripts/action-install.sh"
cp "$ROOT/scripts/action-install.sh" "$ISOLATED_ACTION_INSTALL"
FAKEBIN_GO="$RUN_DIR/fakebin-go"
make_curl_shim "$FAKEBIN_GO" "$GOOD_BIN" "fail_binary"
GO_LOG="$RUN_DIR/go-calls.log"
cat > "$FAKEBIN_GO/go" <<EOF
#!/usr/bin/env bash
set -euo pipefail
echo "\$*" >> "$GO_LOG"
mkdir -p "\${GOBIN:-.}"
cp "$GOOD_BIN" "\${GOBIN}/ci-kit"
chmod +x "\${GOBIN}/ci-kit"
EOF
chmod +x "$FAKEBIN_GO/go"

# Without CI_KIT_VERSION and without go.mod, must fail and never call go install @latest
if (cd "$EMPTY_DIR" && PATH="$FAKEBIN_GO:$PATH" \
  bash "$ISOLATED_ACTION_INSTALL" "$RUN_DIR/action-unpinned" >/dev/null 2>&1); then
  fail "action-install.sh unexpectedly succeeded without pinned version or go.mod"
fi
[[ ! -e "$GO_LOG" ]] || fail "action-install.sh invoked go without pinned version: $(cat "$GO_LOG")"

# With pinned CI_KIT_VERSION and without go.mod, must use @v0.1.0
ACTION_PINNED=$(cd "$EMPTY_DIR" && CI_KIT_VERSION=v0.1.0 PATH="$FAKEBIN_GO:$PATH" \
  bash "$ISOLATED_ACTION_INSTALL" "$RUN_DIR/action-pinned")
[[ -x "$ACTION_PINNED" ]] || fail "action-install.sh did not install via pinned go install"
grep -qx 'install github.com/liorheber/ci-kit/cmd/ci-kit@v0.1.0' "$GO_LOG" || \
  fail "unexpected go invocation: $(cat "$GO_LOG")"

echo "test-install ok"
