# Local runtime for ci-kit prove

Use a disposable, offline Linux VM with a local Docker Engine and its built-in
builder. Start with a **reviewed, credential-free local image** containing
`/bin/sh`, `chmod`, `sleep` and the runtimes you need. Use a trusted copy of
this recipe outside the project under review.

From this directory, replace the example tag with your local one.

```sh
inputs=$(mktemp -d)
mkdir "$inputs/wheels" "$inputs/node_modules"
```

Leave the directories empty for standard library work, or stage reviewed
dependencies matching the image's Linux architecture, libc and runtime versions.

- **Python 3.9+** — Put one wheel per package, including all transitive
  dependencies and pytest for `--record pytest:tests`, in `wheels/`. With
  wheels present, the build needs Python's `venv` and bundled pip. It creates
  a fresh environment on PATH because prove uses `python3 -I`.
- **Node 24** — Copy the contents of a complete, self-contained Linux
  `node_modules` tree into `node_modules/`. Both module systems can resolve
  packages from `/node_modules`. No package manager or install hooks run.
- **Go 1.22.2+** — Use a consistent `vendor/` tree including `modules.txt`
  in each compared commit, or stage a dedicated module cache. The sandbox
  disables downloads, workspaces and cgo.

For non-vendored Go modules, the optional staging helper copies pinned dependencies
from an approved local file proxy. It uses copies of `go.mod` and `go.sum`.
Use a trusted manifest directory and a proxy containing the required module
archives, metadata and checksums. A reviewed Go download cache in the module
proxy layout can be used as the source. Use a simple absolute path to the proxy.
Run once per revision if the two manifests differ.

```sh
./stage-go.sh "$inputs" "$base_manifest_dir" "$local_file_proxy"
./stage-go.sh "$inputs" "$head_manifest_dir" "$local_file_proxy"
```

The helper disables VCS access, remote checksum lookups and toolchain
downloads. It fails if the pinned manifests change or verification fails.
If either command fails, discard the temporary staging directory. Never
copy an entire developer cache into the image. The image contains only the
staged `gomodcache/` at `/opt/prove-gomodcache`. The test command
`python3 -B -m unittest discover -s scripts/prove-runtime` exercises this
path with a synthetic file proxy, without Docker or network access.

Build from the staged dependencies.

```sh
./build.sh my-linux-tools:local "$inputs" ci-kit-runtime:local
```

The script exports a stopped container by local image ID with pulls disabled.
It builds from scratch with networking disabled. Allow disk space for a
temporary filesystem archive. Image metadata, environment and volume contents
are lost. Check the Dockerfile's PATH for unusual toolchain locations.
The image and build cache retain the inputs. Keep them private.

## Smoke test

Keep the checks for your installed runtimes. Omit the pytest import if unused.

```sh
image=$(docker image inspect --format '{{.Id}}' ci-kit-runtime:local) &&
docker run --rm --pull=never --network=none --read-only --user=65532:65532 \
  --cap-drop=ALL --security-opt=no-new-privileges --tmpfs=/tmp:mode=1777 \
  -e HOME=/tmp -e GOTOOLCHAIN=local -e GOPROXY=off --entrypoint=/bin/sh "$image" -ec '
    sleep 0
    python3 -I -B -c "import pytest; print(pytest.__version__)"
    node --version
    go version
  '
```

After checking the image ID, run the [prove preview](../../docs/prove.md)
in the target repository. For the comparison, use the same shell and
verified revisions, for example
`ci-kit prove --sandbox "$image" --base origin/main --head HEAD --json`.
