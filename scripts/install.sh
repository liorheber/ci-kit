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
case "$arch" in
  x86_64|amd64) arch=amd64 ;;
  aarch64|arm64) arch=arm64 ;;
  *)
    echo "unsupported architecture: $arch" >&2
    exit 1
    ;;
esac
case "$os" in
  linux|darwin) ;;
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

if [ "$VERSION" = "latest" ]; then
  url="https://github.com/${REPO}/releases/latest/download/${BIN}_${os}_${arch}"
else
  url="https://github.com/${REPO}/releases/download/${VERSION}/${BIN}_${os}_${arch}"
fi

tmp=$(mktemp)
trap 'rm -f "$tmp"' EXIT
echo "Downloading $url"
if ! curl -fsSL "$url" -o "$tmp"; then
  echo "Release binary not found. Install with: go install github.com/${REPO}/cmd/ci-kit@latest" >&2
  exit 1
fi
chmod +x "$tmp"
mv "$tmp" "${INSTALL_DIR}/${BIN}"
trap - EXIT
echo "Installed ${INSTALL_DIR}/${BIN}"
"${INSTALL_DIR}/${BIN}" version
