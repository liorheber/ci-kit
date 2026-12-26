#!/usr/bin/env bash
# Install ci-kit for a GitHub Action. Prefer a release binary, then a local Go build, then go install.
set -euo pipefail

dest="${1:-${RUNNER_TEMP:-/tmp}/ci-kit-bin}"
mkdir -p "$dest"

os=$(uname -s | tr '[:upper:]' '[:lower:]')
arch=$(uname -m)
case "$arch" in
  x86_64|amd64) arch=amd64 ;;
  aarch64|arm64) arch=arm64 ;;
esac

version="${CI_KIT_VERSION:-}"
bin="$dest/ci-kit"

if [[ -n "$version" && "$version" != "source" ]]; then
  url="https://github.com/liorheber/ci-kit/releases/download/${version}/ci-kit_${os}_${arch}"
  if curl -fsSL "$url" -o "$bin"; then
    chmod +x "$bin"
    echo "$bin"
    exit 0
  fi
fi

root=""
script_source="${BASH_SOURCE[0]}"
while [[ -L "$script_source" ]]; do
  script_dir="$(cd -P "$(dirname "$script_source")" && pwd)"
  script_source="$(readlink "$script_source")"
  if [[ "$script_source" != /* ]]; then
    script_source="$script_dir/$script_source"
  fi
done
script_dir="$(cd -P "$(dirname "$script_source")" && pwd)"
candidate="$(cd -P "$script_dir/.." && pwd)"
if [[ -f "$candidate/go.mod" ]] && grep -Eq '^[[:space:]]*module[[:space:]]+github\.com/liorheber/ci-kit([[:space:]]|$)' "$candidate/go.mod"; then
  root="$candidate"
fi

if [[ -n "$root" ]] && command -v go >/dev/null 2>&1; then
  (cd "$root" && go build -o "$bin" ./cmd/ci-kit)
  echo "$bin"
  exit 0
fi

if command -v go >/dev/null 2>&1; then
  GOBIN="$dest" go install github.com/liorheber/ci-kit/cmd/ci-kit@latest
  echo "$bin"
  exit 0
fi

echo "ci-kit: could not download a release binary or build from source. Install Go or publish a GitHub release." >&2
exit 2
