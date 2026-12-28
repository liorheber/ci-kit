# Local runtime for ci-kit prove

Use a disposable, offline Linux VM with a local Docker Engine and its built-in
builder. Start with a **reviewed, credential-free local image** containing
`/bin/sh`, `chmod`, `sleep` and the runtimes you need. Use a trusted copy of
this recipe outside the project under review.

## Stage from a preview

Run the trusted helper from this directory with Python 3.9+ and Git. Set
`repo`, `base` and `head` to the target checkout and reviewed revisions. Use
dedicated, reviewed directories of credential-free Linux artifacts that
match the runtime image. Omit flags for languages that need no staging.
The output directory must be new.

```sh
work=$(mktemp -d)
inputs="$work/inputs"
ci-kit prove --cwd "$repo" --dry-run --base "$base" --head "$head" --json > "$work/preview.json" &&
  python3 -I stage.py "$work/preview.json" "$inputs" --repo "$repo" \
    --wheels "$wheelhouse" --node-modules "$reviewed_node_modules" \
    --go-proxy "$local_file_proxy"
```

Inspect `base_project` and `head_project` in the preview. The helper reads
regular Git blobs from the indicated commits, ignoring dirty edits. It
rejects truncated plans and limits reads to 4 MiB per manifest and 16 MiB
in total. It never invokes npm, pip, project scripts or a remote proxy.

| Input | Selection |
| --- | --- |
| `--wheels` | All listed `requirements*.txt` files with one exact `name==version` per line. Pin transitive packages too. Provide one matching wheel per pin. When a pin has `--hash=sha256:…` entries, the wheel must match one on every applicable line. Continued lines are supported. |
| `--wheels` with `--uv-lock` | Follow each committed uv lock’s dependency graph and check wheel filenames and SHA-256 hashes. See [uv workspaces](#uv-workspaces). |
| `--node-modules` | npm v2/v3 `package-lock.json` or `npm-shrinkwrap.json`. Copies only the listed package directories, including scoped and nested dependencies. Checks installed versions, skips absent optional packages and rejects linked packages. |
| `--npm-cache` | Instead of `--node-modules`, supply a reviewed npm `_cacache` directory. Requires one SHA-512 integrity value for each npm v2/v3 lock entry. Only matching local tarballs are unpacked. |
| `--go-proxy` | Each listed `go.mod` with its sibling `go.sum`, using `stage-go.sh` below. Replacements require manual review. |

By default both commits use the same image. Conflicting Python pins or Node versions
at the same path stop staging. Verify artifact provenance separately.
Filename and installed version checks cannot authenticate the bytes or
prove that dependencies are complete. Node workspaces, other lock formats and
project-specific build steps may need manual preparation. Review the
staged directory before continuing to [build](#build-the-image).

Cached npm packages must contain plain files under `package/`. Links, bundled
`node_modules`, install steps and native compilation are unsupported. Compressed
packages are limited to 32 MiB each, expanded archives to 96 MiB each and
512 MiB total, with at most 100,000 entries. No registry is queried.
Check pin provenance independently. A changed lock can refer to different code.

## uv workspaces

Use Python 3.11+ for staging. Supply one reviewed Linux wheel per selected
package and version. The helper reads each snapshot’s `uv.lock` files from
the preview, ignores `requirements*.txt` and follows runtime dependencies
from editable and virtual workspace members. It includes transitive
dependencies and extras requested by those dependencies. It neither copies
workspace source into the image nor builds local projects. The checked-out
code must be importable from its source roots.

For one image covering both snapshots, run the following after the preview.

```sh
python3 -I stage.py "$work/preview.json" "$work/shared" --repo "$repo" \
  --wheels "$wheelhouse" --uv-lock
```

If versions differ, stage each snapshot separately. Use separate wheelhouses
when the same filename has different hashes. This example includes the
`test` dependency group. Repeat `--uv-group` for additional groups or omit
it for runtime dependencies only.

```sh
for side in base head; do
  python3 -I stage.py "$work/preview.json" "$work/$side" --repo "$repo" \
    --revision "$side" --wheels "$wheelhouse" --uv-lock --uv-group test || exit 1
done
```

Inspect both directories, then [build one image per revision](#different-dependencies-on-each-side).
The helper accepts uv lock version 1 with up to 2,048 packages and 8,192
dependency references per lock. HTTPS wheel URLs supply filenames only.
Each wheel is limited to 256 MiB, 1 GiB expanded and 100,000 entries.
After verifying the hash, the helper checks the distribution name, version
and unconditional `Requires-Dist` entries against each contributing lock.
The image build runs `pip check` for the installed Python and platform.

Missing packages, ambiguous versions, conditional lock edges, Git sources,
source-only distributions and unverified wheels stop staging. For those
projects, use a [reviewed runtime lock](#projects-without-a-complete-lock).
Check that the image matches the lock’s Python and platform requirements.

## Projects without a complete lock

For a project that specifies ranges, prepare a reviewed **runtime** lock
outside the checkout. Include all transitive dependencies. Use the same
lock and artifacts on both sides. Record how you chose the versions. A
compatible environment may differ from the one used when the PR landed.

- `--python-lock` replaces requirements discovery with a file of exact
  `name==version --hash=sha256:…` pins. Every pin must have a hash.
- `--npm-lock` replaces npm lock discovery with an npm v2/v3 lock. Supply
  `--npm-cache` or `--npm-tarballs` and a SHA-512 integrity value for each
  package. The latter reads a directory of `name-version.tgz` archives.
  For `@team/tool`, use `tool-version.tgz`. Use a cache for conflicting
  archive names. Tarballs also work with committed npm locks.

Use the artifact directories and preview from the previous step.
Omit flags for languages you do not use.

```sh
python3 -I stage.py "$work/preview.json" "$work/pinned" --repo "$repo" \
  --wheels "$wheelhouse" --python-lock "$reviewed_requirements" \
  --npm-tarballs "$tarballs" --npm-lock "$reviewed_npm_lock"
```

The helper checks local bytes and never downloads or resolves a package.
Missing required packages and hash mismatches stop staging. Keep the
reviewed locks, image IDs and reports together.

## Legacy Go dependencies

Use `--gopath-lock` when the project uses GOPATH and its dependencies are
absent from `vendor`. Supply a reviewed JSON array outside the checkout.
Each entry contains `module`, `version` and the lowercase `sha256` of the
exact module zip. For `example.org/team/util` at `v1.0.0`, place
`util@v1.0.0.zip` beside the lock. Include all dependencies. Check the
archives against a trusted source before pinning them.

```sh
python3 -I stage.py "$work/preview.json" "$work/legacy" --repo "$repo" \
  --gopath-lock "$reviewed_go_lock"
```

Build the image from `$work/legacy`. Run Prove with `--sandbox` and
`--go-import` using the checkout's canonical import path. The container
searches its snapshot first and `/opt/prove-gopath/src` second. Module
mode and the developer's local workspace remain outside this lookup.
The lock accepts up to 256 nonoverlapping module roots. Each archive
is limited to 32 MiB and the expanded tree to 512 MiB and 100,000 files.

## Different dependencies on each side

For a dependency upgrade, stage each revision into a new directory. This
example uses a reviewed local npm cache. Review both outputs before building.

```sh
for side in base head; do
  python3 -I stage.py "$work/preview.json" "$work/$side" --repo "$repo" \
    --revision "$side" --npm-cache "$reviewed_cache" || exit 1
done
```

```sh
./build.sh my-linux-tools:local "$work/base" ci-kit-base:local &&
  ./build.sh my-linux-tools:local "$work/head" ci-kit-head:local &&
  base_image=$(docker image inspect --format '{{.Id}}' ci-kit-base:local) &&
  head_image=$(docker image inspect --format '{{.Id}}' ci-kit-head:local) &&
  ci-kit prove --cwd "$repo" --base "$base" --head "$head" --json \
    --sandbox "$base_image" --head-sandbox "$head_image"
```

## Stage manually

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
- **JDK 17+** — Include both `java` and `javac` on PATH in the image.
  Maven and Gradle manifests are layout hints. Staging does not resolve
  Java dependencies or run project build tools.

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

## Build the image

Replace the example tag with your local one.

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
    javac -version
    java -version
  '
```

After checking the image ID, run the [prove preview](../../docs/prove.md)
in the target repository. For the comparison, use the same shell and
verified revisions, for example
`ci-kit prove --sandbox "$image" --base origin/main --head HEAD --json`.
