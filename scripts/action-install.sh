#!/usr/bin/env bash
# Install ci-kit for a GitHub Action. Never substitute a source build for a release.
set -euo pipefail

dest="${1:-${RUNNER_TEMP:-/tmp}/ci-kit-bin}"
if command -v cygpath >/dev/null 2>&1; then
  dest=$(cygpath -u "$dest")
fi
mkdir -p "$dest"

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
    echo "ci-kit: unsupported architecture: $arch" >&2
    exit 1
    ;;
esac
case "$os" in
  linux|darwin|windows) ;;
  *)
    echo "ci-kit: unsupported OS: $os" >&2
    exit 1
    ;;
esac

version="${CI_KIT_VERSION:-}"
# Use the action's ref, never the caller's GITHUB_REF or a floating latest.
if [[ -z "$version" && "${CI_KIT_ACTION_REF:-}" =~ ^v[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?$ ]]; then
  version="$CI_KIT_ACTION_REF"
fi
bin="$dest/ci-kit$suffix"
asset="ci-kit_${os}_${arch}${suffix}"

verify_checksum() {
  local file="$1"
  local checksums_file="$2"
  local target="$3"
  local expected actual

  expected=$(awk -v target="$target" '
    { sub(/\r$/, "") }
    $2 == target || $2 == "*" target || $2 == "./" target { print $1; exit }
  ' "$checksums_file")

  if [[ -z "$expected" ]]; then
    echo "ci-kit: checksum for ${target} not found in checksums.txt" >&2
    return 1
  fi
  if [[ ! "$expected" =~ ^[0-9a-fA-F]{64}$ ]]; then
    echo "ci-kit: invalid checksum format for ${target}" >&2
    return 1
  fi
  expected=$(printf '%s' "$expected" | tr '[:upper:]' '[:lower:]')

  if command -v sha256sum >/dev/null 2>&1; then
    actual=$(sha256sum "$file" | awk '{print $1}')
  elif command -v shasum >/dev/null 2>&1; then
    actual=$(shasum -a 256 "$file" | awk '{print $1}')
  else
    echo "ci-kit: neither sha256sum nor shasum is available to verify checksum" >&2
    return 1
  fi
  actual=$(printf '%s' "$actual" | tr '[:upper:]' '[:lower:]')

  if [[ "$actual" != "$expected" ]]; then
    echo "ci-kit: checksum verification failed for ${target}: expected ${expected}, got ${actual}" >&2
    return 1
  fi
}

if [[ -n "$version" && "$version" != "source" ]]; then
  if [[ "$version" == "latest" ]]; then
    if effective_url=$(curl -fsSLI -o /dev/null -w '%{url_effective}' "https://github.com/liorheber/ci-kit/releases/latest"); then
      if [[ "$effective_url" == */releases/tag/* ]]; then
        base_url="https://github.com/liorheber/ci-kit/releases/download/${effective_url##*/}"
      else
        base_url="https://github.com/liorheber/ci-kit/releases/latest/download"
      fi
    else
      base_url=""
    fi
  else
    base_url="https://github.com/liorheber/ci-kit/releases/download/${version}"
  fi

  if [[ -n "$base_url" ]]; then
    tmp_dir=$(mktemp -d)
    trap 'rm -rf "$tmp_dir"' EXIT
    tmp_bin="${tmp_dir}/${asset}"
    checksums_file="${tmp_dir}/checksums.txt"

    if curl -fsSL "${base_url}/${asset}" -o "$tmp_bin"; then
      if ! curl -fsSL "${base_url}/checksums.txt" -o "$checksums_file"; then
        echo "ci-kit: failed to download checksums from ${base_url}/checksums.txt" >&2
        exit 1
      fi
      if ! verify_checksum "$tmp_bin" "$checksums_file" "$asset"; then
        exit 1
      fi
      chmod +x "$tmp_bin"
      mv "$tmp_bin" "$bin"
      rm -rf "$tmp_dir"
      trap - EXIT
      echo "$bin"
      exit 0
    fi
    rm -rf "$tmp_dir"
    trap - EXIT
  fi
  echo "ci-kit: no verified $asset available for $version. Check the release tag or set version to source to build with Go." >&2
  exit 1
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

echo "ci-kit: source builds require the action checkout and Go 1.22.2 or later. For a binary, select a published release tag." >&2
exit 2
