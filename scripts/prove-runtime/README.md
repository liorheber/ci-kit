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

Leave both directories empty for standard library work, or stage reviewed
dependencies matching the image's Linux architecture, libc and runtime versions.

- **Python 3.9+** — Put one wheel per package, including all transitive
  dependencies and pytest for `--record pytest:tests`, in `wheels/`. With
  wheels present, the build needs Python's `venv` and bundled pip. It creates
  a fresh environment on PATH because prove uses `python3 -I`.
- **Node 24** — Copy the contents of a complete, self-contained Linux
  `node_modules` tree into `node_modules/`. Both module systems can resolve
  packages from `/node_modules`. No package manager or install hooks run.
- **Go 1.22.2+** — Each module with external imports needs a consistent
  `vendor/` tree including `modules.txt` in each compared commit (module
  directive `go 1.14` or later). The read-only snapshot hides image files
  under `/src`. The sandbox disables module downloads, workspaces and cgo.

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
