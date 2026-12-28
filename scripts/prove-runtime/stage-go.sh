#!/bin/sh
# Copy only pinned modules from a reviewed, offline file proxy into a clean
# cache. Work on copies of manifests, never on files in the source checkout.
set -eu
if [ "$#" -ne 3 ] || [ ! -d "$1" ] || [ ! -d "$2" ] || [ ! -d "$3" ]; then
    echo 'usage: stage-go.sh INPUTS_DIRECTORY MODULE_DIRECTORY LOCAL_PROXY_DIRECTORY' >&2
    exit 2
fi
cache=$(cd "$1" && pwd -P)/gomodcache
proxy=$(cd "$3" && pwd -P)
# Reject Go proxy separators and URL metacharacters. Do not permit a
# fallback proxy, VCS resolution, remote toolchain or checksum downloads.
case "$proxy" in
    *[!a-zA-Z0-9_./-]*) echo 'use a simple absolute path for the local proxy' >&2; exit 2;;
esac
if [ -L "$cache" ] || [ -d "$cache/cache/vcs" ]; then
    echo 'use a dedicated plain cache without VCS metadata' >&2
    exit 2
fi
for file in go.mod go.sum; do
    if [ ! -f "$2/$file" ] || [ -L "$2/$file" ]; then
        echo 'expected reviewed go.mod and go.sum files' >&2
        exit 2
    fi
done
work=$(mktemp -d)
trap 'rm -r "$work"' EXIT
trap 'exit 1' INT TERM HUP
cp "$2/go.mod" "$2/go.sum" "$work/"
mkdir -p "$cache"
(
    cd "$work"
    export GOENV=off GOTOOLCHAIN=local GOWORK=off GOFLAGS='' GOTELEMETRY=off
    export GOSUMDB=off GONOPROXY=none GOPRIVATE='' GOVCS='*:off'
    export GOMODCACHE="$cache" GOPROXY="file://$proxy"
    go mod download
    go mod verify
)
for file in go.mod go.sum; do
    if ! cmp -s "$work/$file" "$2/$file"; then
        echo 'manifest changed during staging. Discard the staging directory and check dependency pins.' >&2
        exit 1
    fi
done
