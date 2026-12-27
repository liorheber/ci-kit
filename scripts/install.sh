#!/bin/sh
# Install the latest ci-kit binary for this OS/arch.
# Usage: curl -fsSL https://raw.githubusercontent.com/liorheber/ci-kit/main/scripts/install.sh | sh
set -eu

REPO="liorheber/ci-kit"
BIN="ci-kit"
VERSION="${CI_KIT_VERSION:-latest}"
INSTALL_DIR="${CI_KIT_INSTALL_DIR:-}"

os=$(uname -s | tr '[:upper:]' '[:lower:]')
arch=$(uname -m)
suffix=""
case "$os" in
  mingw*|msys*|cygwin*)
    os=windows
    suffix=.exe
    arch="${PROCESSOR_ARCHITEW6432:-${PROCESSOR_ARCHITECTURE:-$arch}}"
    ;;
esac
case "$arch" in
  x86_64|amd64|AMD64) arch=amd64 ;;
  aarch64|arm64|ARM64) arch=arm64 ;;
  *)
    echo "unsupported architecture: $arch" >&2
    exit 1
    ;;
esac
case "$os" in
  linux|darwin|windows) ;;
  *)
    echo "unsupported OS: $os" >&2
    exit 1
    ;;
esac

if [ -z "$INSTALL_DIR" ]; then
  if [ -d /usr/local/bin ] && [ -w /usr/local/bin ]; then
    INSTALL_DIR=/usr/local/bin
  else
    INSTALL_DIR="${HOME}/.local/bin"
  fi
fi
mkdir -p "$INSTALL_DIR"

asset="${BIN}_${os}_${arch}${suffix}"

if [ "$VERSION" = "latest" ]; then
  if ! effective_url=$(curl -fsSLI -o /dev/null -w '%{url_effective}' "https://github.com/${REPO}/releases/latest"); then
    echo "Failed to resolve latest release tag for ${REPO}" >&2
    exit 1
  fi
  case "$effective_url" in
    */releases/tag/*)
      resolved_tag="${effective_url##*/}"
      base_url="https://github.com/${REPO}/releases/download/${resolved_tag}"
      ;;
    *)
      base_url="https://github.com/${REPO}/releases/latest/download"
      ;;
  esac
else
  base_url="https://github.com/${REPO}/releases/download/${VERSION}"
fi

url="${base_url}/${asset}"
checksums_url="${base_url}/checksums.txt"

tmp_dir=$(mktemp -d)
trap 'rm -rf "$tmp_dir"' EXIT
tmp_bin="${tmp_dir}/${asset}"
checksums_file="${tmp_dir}/checksums.txt"

echo "Downloading $url"
if ! curl -fsSL "$url" -o "$tmp_bin"; then
  echo "Release binary not found. Install with: go install github.com/${REPO}/cmd/ci-kit@<version>" >&2
  exit 1
fi

echo "Downloading $checksums_url"
if ! curl -fsSL "$checksums_url" -o "$checksums_file"; then
  echo "Failed to download checksums from $checksums_url" >&2
  exit 1
fi

expected=$(awk -v target="$asset" '
  { sub(/\r$/, "") }
  $2 == target || $2 == "*" target || $2 == "./" target { print $1; exit }
' "$checksums_file")

if [ -z "$expected" ]; then
  echo "Checksum for ${asset} not found in checksums.txt" >&2
  exit 1
fi
case "$expected" in
  *[!0-9a-fA-F]*)
    echo "Invalid checksum format for ${asset}" >&2
    exit 1
    ;;
esac
if [ "${#expected}" -ne 64 ]; then
  echo "Invalid checksum length for ${asset}" >&2
  exit 1
fi
expected=$(printf '%s' "$expected" | tr '[:upper:]' '[:lower:]')

if command -v sha256sum >/dev/null 2>&1; then
  actual=$(sha256sum "$tmp_bin" | awk '{print $1}')
elif command -v shasum >/dev/null 2>&1; then
  actual=$(shasum -a 256 "$tmp_bin" | awk '{print $1}')
else
  echo "Neither sha256sum nor shasum is available to verify checksum" >&2
  exit 1
fi
actual=$(printf '%s' "$actual" | tr '[:upper:]' '[:lower:]')

if [ "$actual" != "$expected" ]; then
  echo "Checksum verification failed for ${asset}: expected ${expected}, got ${actual}" >&2
  exit 1
fi

chmod +x "$tmp_bin"
mv "$tmp_bin" "${INSTALL_DIR}/${BIN}${suffix}"
rm -rf "$tmp_dir"
trap - EXIT
echo "Installed ${INSTALL_DIR}/${BIN}${suffix}"
"${INSTALL_DIR}/${BIN}${suffix}" version
