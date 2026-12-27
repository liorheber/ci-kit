#!/bin/sh
# Build from a reviewed local Linux toolchain without starting the base image.
set -eu
if [ "$#" -ne 3 ] || [ ! -d "$2" ]; then
    echo "usage: $0 LOCAL_BASE INPUTS_DIRECTORY OUTPUT_TAG" >&2
    exit 2
fi

base=$(docker image inspect --format '{{.Id}}' -- "$1")
work=$(mktemp -d)
container=
cleanup() {
    if [ -n "$container" ]; then
        docker rm -v "$container" >/dev/null
    fi
    rm -r "$work"
}
trap cleanup EXIT
trap 'exit 1' INT TERM HUP

# Send only these inputs, never the working tree or a Docker config directory.
for dir in wheels node_modules; do
    if [ -d "$2/$dir" ] && [ ! -L "$2/$dir" ]; then
        cp -R "$2/$dir" "$work/$dir"
    elif [ -e "$2/$dir" ] || [ -L "$2/$dir" ]; then
        echo "expected a plain directory for $dir" >&2
        exit 2
    else
        mkdir "$work/$dir"
    fi
done
container=$(docker create --pull=never --network=none --entrypoint=/bin/sh "$base")
docker export --output="$work/rootfs.tar" "$container"
docker build --network=none --pull=false --tag "$3" \
    --file "$(dirname "$0")/Dockerfile" "$work"
docker image inspect --format '{{.Id}}' -- "$3"
