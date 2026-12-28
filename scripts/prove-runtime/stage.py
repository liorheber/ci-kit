"""Prepare offline build inputs for both commits from a trusted prove preview."""
import argparse
import base64
from email.parser import BytesHeaderParser
import gzip
import hashlib
import io
import json
import os
from pathlib import Path
import re
import shutil
import subprocess
import sys
import tempfile
import tarfile
from urllib.parse import unquote, urlsplit
import zipfile
import zlib
import stat


class Invalid(Exception):
    pass


def require(ok, message):
    if not ok:
        raise Invalid(message)


def read_json(file, limit=4 << 20):
    require(file.is_file() and not file.is_symlink() and file.stat().st_size <= limit,
            "expected a bounded regular JSON file")
    return json.loads(file.read_bytes())


def manifests(report, repo, revision):
    require(report["command"] == "prove" and report["status"] == "preview", "expected prove --dry-run --json")
    remaining = 16 << 20

    def git(*args):
        return subprocess.run(["git", "--literal-pathspecs", *args], cwd=repo,
                              env={"PATH": os.environ["PATH"], "GIT_ALLOW_PROTOCOL": "",
                                   "GIT_NO_LAZY_FETCH": "1", "GIT_NO_REPLACE_OBJECTS": "1"},
                              capture_output=True, check=True, timeout=15).stdout

    for side in (("base", "head") if revision == "both" else (revision,)):
        sha = report[side]
        plan = report[side + "_project"]
        require(re.fullmatch(r"[0-9a-f]{40}|[0-9a-f]{64}", sha) and plan["truncated"] is False,
                "expected full revision IDs and complete project plans")
        names = plan.get("manifests", []) + plan.get("lockfiles", [])
        require(len(names) <= 128, "too many manifests")

        def read(name):
            # Never read named paths from the working tree. Verify object type
            # and length before requesting a blob, including companion go.sum.
            nonlocal remaining
            entry = git("ls-tree", "-lz", sha, "--", name)
            meta, _, found = entry.partition(b"\t")
            require(found == name.encode() + b"\0" and meta.startswith((b"100644 blob ", b"100755 blob ")),
                    "missing or non-regular committed manifest")
            size = int(meta.split()[3])
            require(0 <= size <= min(4 << 20, remaining), "manifest read limit exceeded")
            remaining -= size
            return git("cat-file", "blob", meta.split()[2].decode())

        for name in names:
            require(len(name) <= 512 and re.fullmatch(r"[a-zA-Z0-9_][a-zA-Z0-9_.-]*(/[a-zA-Z0-9_][a-zA-Z0-9_.-]*)*", name),
                    "unsafe manifest path")
            yield side, Path(name), read


def integrity_path(cache, integrity):
    require(isinstance(integrity, str) and re.fullmatch(r"sha512-[A-Za-z0-9+/]{86}==", integrity),
            "expected one SHA-512 integrity value per npm package")
    digest = base64.b64decode(integrity[7:], validate=True)
    require(base64.b64encode(digest).decode() == integrity[7:], "invalid integrity encoding")
    key = digest.hex()
    file = cache
    for part in ("content-v2", "sha512", key[:2], key[2:4], key[4:]):
        file /= part
        require(not file.is_symlink(), "linked npm cache entries are unsupported")
    return file, digest


def unpack_cached(file, digest, package, remaining):
    # Check integrity before parsing. Bound even extended tar headers and
    # directory-only archives. Never restore archive ownership or links.
    require(file.is_file() and file.stat().st_size <= 32 << 20, "missing or oversized npm cache entry")
    blob = file.read_bytes()
    require(hashlib.sha512(blob).digest() == digest, "npm cache integrity mismatch")
    with gzip.GzipFile(fileobj=io.BytesIO(blob)) as stream:
        limit = min(remaining["bytes"], 96 << 20)
        tar = stream.read(limit + 1)
    require(len(tar) <= limit, "npm staging byte limit exceeded")
    remaining["bytes"] -= len(tar)
    package.mkdir(parents=True)
    with tarfile.open(fileobj=io.BytesIO(tar), mode="r:") as archive:
        for item in archive:
            remaining["entries"] -= 1
            require(remaining["entries"] >= 0, "npm staging entry limit exceeded")
            if item.isdir() and item.name == "package":
                continue
            parts = item.name.split("/")
            require(2 <= len(parts) <= 48 and parts[0] == "package" and len(item.name) <= 512 and
                    not re.search(r"[\\:\x00-\x1f]", item.name) and
                    all(part and part not in (".", "..") and not part.endswith((" ", ".")) and
                        part.lower() not in ("node_modules", ".git", ".npmrc", ".env") for part in parts),
                    "unsafe cached package path")
            target = package.joinpath(*parts[1:])
            if item.isdir():
                target.mkdir(parents=True, exist_ok=True)
                continue
            require(item.isreg() and not item.issparse() and 0 <= item.size <= len(tar),
                    "expected regular npm package files")
            target.parent.mkdir(parents=True, exist_ok=True)
            with archive.extractfile(item) as source, target.open("xb") as output:
                shutil.copyfileobj(source, output)
                require(output.tell() == item.size, "incomplete package file")


def python_pins(data):
    # A pip-compile export may give one SHA-256 per platform on continued lines.
    for line in data.decode().replace("\r\n", "\n").replace("\\\n", " ").splitlines():
        fields = line.partition("#")[0].split()
        if not fields:
            continue
        pin = re.fullmatch(r"([a-zA-Z0-9_.-]+)==([a-zA-Z0-9_.+!-]+)", fields[0])
        require(pin, "expected one exact Python pin per line")
        hashes = set()
        for field in fields[1:]:
            match = re.fullmatch(r"--hash=sha256:([a-fA-F0-9]{64})", field)
            require(match, "unsupported Python pin option")
            hashes.add(("", match[1].lower()))
        yield pin[1], pin[2], frozenset(hashes)


def normalize(name):
    return re.sub("[-_.]+", "-", name.lower())


def uv_wheels(package):
    # URLs never become filesystem paths. Bind the exact reviewed filename
    # to its own digest, not to all platform artifacts for this version.
    hashes = {}
    for wheel in package.get("wheels", []):
        url = urlsplit(wheel["url"])
        filename = unquote(url.path.rsplit("/", 1)[-1], errors="strict")
        digest = re.fullmatch(r"sha256:([a-fA-F0-9]{64})", wheel["hash"])
        require(url.scheme == "https" and url.netloc and digest and
                re.fullmatch(r"[A-Za-z0-9_][A-Za-z0-9_.+!-]{1,250}\.whl", filename)
                and filename not in hashes, "expected unique uv wheel names and SHA-256 hashes")
        hashes[filename] = digest[1].lower()
    require(hashes, "missing locked uv wheel")
    return frozenset(hashes.items())


def uv_pins(data, groups, found, declared):
    """Walk one committed lock. Do not combine dependency edges across revisions."""
    try:
        import tomllib
    except ImportError:
        raise Invalid("--uv-lock needs Python 3.11 or later") from None
    lock = tomllib.loads(data.decode())
    packages = lock.get("package")
    require(type(lock.get("version")) is int and lock["version"] == 1 and
            isinstance(packages, list) and 1 <= len(packages) <= 2048,
            "expected a uv v1 lock with up to 2048 packages")
    by_name, roots, pending = {}, set(), []
    budget = 8192

    def enqueue(edges):
        nonlocal budget
        require(isinstance(edges, list) and len(edges) <= budget, "invalid or oversized uv dependency graph")
        budget -= len(edges)
        pending.extend(edges)

    for package in packages:
        name = normalize(package["name"])
        require(re.fullmatch(r"[a-z0-9][a-z0-9-]{0,199}", name), "invalid uv package name")
        by_name.setdefault(name, []).append(package)
        source = package["source"]
        require(isinstance(source, dict), "invalid uv package source")
        if set(source) in ({"virtual"}, {"editable"}):
            path = next(iter(source.values()))
            require(path == "." or re.fullmatch(r"[a-zA-Z0-9_][a-zA-Z0-9_.-]*(/[a-zA-Z0-9_][a-zA-Z0-9_.-]*)*", path),
                    "expected an in-project uv workspace member")
            roots.add(name)
            enqueue([{"name": name}])
            dev = package.get("dev-dependencies", {})
            require(isinstance(dev, dict), "invalid uv dependency groups")
            for group in groups:
                if group in dev:
                    found.add(group)
                    enqueue(dev[group])
    require(roots, "uv lock has no editable or virtual project")
    members = lock.get("manifest", {}).get("members", [])
    require(isinstance(members, list) and all(normalize(member) in roots for member in members),
            "missing uv workspace member")
    expanded = set()
    while pending:
        edge = pending.pop()
        require(isinstance(edge, dict) and set(edge) <= {"name", "version", "source", "extra"},
                "unsupported uv dependency marker or edge")
        name = normalize(edge["name"])
        choices = by_name.get(name, [])
        require(len(choices) == 1, "missing or ambiguous uv dependency")
        package = choices[0]
        require(not package.get("resolution-markers") and
                all(k not in edge or edge[k] == package.get(k) for k in ("version", "source")),
                "conditional or inconsistent uv dependency")
        extras = edge.get("extra", [])
        require(isinstance(extras, list), "invalid uv extras")
        for extra in extras:
            optional = package.get("optional-dependencies", {})
            require(isinstance(extra, str) and extra in optional, "unlocked uv extra")
            if (name, extra) not in expanded:
                expanded.add((name, extra))
                enqueue(optional[extra])
        if name in expanded:
            continue
        expanded.add(name)
        enqueue(package.get("dependencies", []))
        edges = {normalize(dep["name"]) for dep in package.get("dependencies", [])}
        if name in roots:
            requirements = package.get("metadata", {}).get("requires-dist", [])
            require(isinstance(requirements, list) and all(
                dep.get("marker") or normalize(dep["name"]) in edges for dep in requirements),
                "missing declared uv project dependency")
            continue
        require(set(package["source"]) == {"registry"} and
                isinstance(package["source"]["registry"], str) and package["source"]["registry"] and
                re.fullmatch(r"[a-zA-Z0-9_.+!-]{1,128}", package["version"]),
                "expected a versioned registry package in uv lock")
        # A shared image must not conceal an incomplete dependency graph
        # on one side by borrowing a pin from another lock or revision.
        declared.setdefault(name, edges).intersection_update(edges)
        yield name, package["version"], uv_wheels(package)


def verify_uv_wheel(path, name, version, dependencies):
    # Inspect the hash-verified copy only. No installation, extraction,
    # project imports or package hooks on the staging host.
    with zipfile.ZipFile(path) as wheel:
        require(len(wheel.infolist()) <= 100000, "too many uv wheel entries")
        seen, metadata = set(), []
        remaining = 1 << 30
        for item in wheel.infolist():
            entry = item.filename
            parts = entry.removesuffix("/").split("/")
            remaining -= item.file_size
            require(remaining >= 0 and item.orig_filename == entry and len(entry) <= 1024
                    and not re.search(r"[\\:\x00-\x1f]", entry) and entry not in seen
                    and all(part and not part.endswith((" ", ".")) for part in parts)
                    and stat.S_IFMT(item.external_attr >> 16) in (0, stat.S_IFDIR if item.is_dir() else stat.S_IFREG),
                    "unsafe or oversized uv wheel entry")
            seen.add(entry)
            if len(parts) == 2 and parts[0].endswith(".dist-info") and parts[1] == "METADATA":
                metadata.append(item)
        require(len(metadata) == 1 and metadata[0].file_size <= 2 << 20, "expected one bounded wheel METADATA")
        headers = BytesHeaderParser().parsebytes(wheel.read(metadata[0]))
    require(not headers.defects and len(headers.get_all("Name", [])) == 1 and
            normalize(headers["Name"]) == name and headers.get_all("Version") == [version],
            "wheel metadata does not match uv lock")
    for requirement in headers.get_all("Requires-Dist", []):
        # The Linux image's pip check validates version ranges and markers.
        # Here we can prove unconditional edges without a resolver.
        if ";" in requirement:
            continue
        dep = re.match(r"^([a-zA-Z0-9][a-zA-Z0-9_.-]*)(?=\s|\[|[<>=!~(]|$)", requirement.strip())
        require(dep and normalize(dep[1]) in dependencies, "missing required dependency in uv lock")


def stage_wheels(pins, wheelhouse, dest, *, uv_dependencies=None):
    needed = {normalize(name): set() for name, _, _ in pins}
    checks = {}
    for name, version, hashes in pins:
        if hashes:
            checks.setdefault(normalize(name), []).append(hashes)
        needed[normalize(name)].add(version)
    require((needed or uv_dependencies is not None) and all(len(versions) == 1 for versions in needed.values()),
            "missing or conflicting Python pins")
    staged = set()
    dest.mkdir()
    for wheel in wheelhouse.glob("*.whl"):
        parts = wheel.name.split("-")
        name = normalize(parts[0])
        if name not in needed or len(parts) < 5 or parts[1] not in needed[name]:
            continue
        require(name not in staged, "ambiguous wheel selection")
        require(wheel.is_file() and not wheel.is_symlink(),
                "expected a regular wheel")
        if uv_dependencies is not None:
            require(wheel.stat().st_size <= 256 << 20, "oversized uv wheel")
        with wheel.open("rb") as src, (dest / wheel.name).open("xb") as dst:
            digest = hashlib.sha256()
            for block in iter(lambda: src.read(1 << 20), b""):
                digest.update(block)
                dst.write(block)
        require(all((wheel.name, digest.hexdigest()) in hashes or ("", digest.hexdigest()) in hashes
                    for hashes in checks.get(name, ())),
                "wheel integrity mismatch")
        if uv_dependencies is not None:
            verify_uv_wheel(dest / wheel.name, name, parts[1], uv_dependencies[name])
        staged.add(name)
    require(staged == needed.keys(), "missing pinned wheel")


def stage_node(packages, source, dest, cache, tarballs=None):
    def exclude(directory, entries):
        for name in entries:
            if name != "node_modules":
                file = Path(directory) / name
                require(not file.is_symlink() and (file.is_dir() or file.is_file()),
                        "expected plain files inside Node packages")
                require(name not in (".git", ".npmrc", ".env"), "unexpected Node package metadata")
        return {"node_modules"}

    require(packages, "no supported locked Node dependencies")
    remaining = {"bytes": 512 << 20, "entries": 100000}
    for relative, (version, optional, integrity) in sorted(packages.items()):
        # Only npm's node_modules paths, including scopes and nested packages.
        require(len(relative) <= 512 and re.fullmatch(
            r"node_modules/(?:@[A-Za-z0-9_.-]+/)?[a-zA-Z0-9_][a-zA-Z0-9_.-]*"
            r"(?:/node_modules/(?:@[A-Za-z0-9_.-]+/)?[a-zA-Z0-9_][a-zA-Z0-9_.-]*)*", relative),
            "unsupported npm dependency path")
        path = Path(relative).relative_to("node_modules")
        if cache or tarballs:
            file, digest = integrity_path(cache or tarballs, integrity)
            if tarballs:
                require(re.fullmatch(r"[0-9][a-zA-Z0-9_.+-]{0,120}", version),
                        "invalid npm package version")
                file = tarballs / (path.name + "-" + version + ".tgz")
                require(not file.is_symlink(), "linked npm tarball")
            if optional and not file.exists():
                continue
            unpack_cached(file, digest, dest / path, remaining)
            require(read_json(dest / path / "package.json")["version"] == version,
                    "cached Node package does not match lock")
            continue
        package = source
        for part in path.parts:
            package /= part
            require(not package.is_symlink(), "linked Node packages are unsupported")
        if optional and not package.exists():
            continue
        require(read_json(package / "package.json")["version"] == version,
                "installed Node package does not match lock")
        shutil.copytree(package, dest / path, ignore=exclude)


def reviewed_lock(path, repo):
    require(path.is_file() and not path.is_symlink() and path.stat().st_size <= 4 << 20
            and not path.resolve().is_relative_to(repo.resolve()),
            "use a reviewed regular lock file outside the checkout")
    return path.read_bytes()


def add_packages(packages, data):
    lock = json.loads(data)
    require(lock["lockfileVersion"] in (2, 3), "expected an npm lock v2 or v3")
    for key, entry in lock["packages"].items():
        if not key:
            continue
        require(not entry.get("link") and isinstance(entry.get("version"), str),
                "expected versioned Node packages without links")
        version = entry["version"]
        integrity = entry.get("integrity")
        old, optional, previous = packages.get(key, (version, True, integrity))
        require(integrity == previous, "conflicting npm integrity values")
        require(old == version, "conflicting Node versions across projects or revisions")
        packages[key] = (version, optional and entry.get("optional") is True, integrity)


def stage_gopath(lock, repo, dest):
    """Install a reviewed, exact module set as source for legacy GOPATH builds."""
    entries = json.loads(reviewed_lock(lock, repo))
    require(type(entries) is list and 1 <= len(entries) <= 256, "expected a nonempty GOPATH lock")
    remaining, files = 512 << 20, 100000
    modules = set()
    for entry in entries:
        require(type(entry) is dict and set(entry) == {"module", "version", "sha256"},
                "expected module, version and sha256")
        module, version = entry["module"], entry["version"]
        require(len(module) <= 240 and all(re.fullmatch(r"[a-zA-Z0-9_][a-zA-Z0-9_.-]*", part)
                and not part.endswith(".") for part in module.split("/")), "invalid module path")
        require(re.fullmatch(r"v[0-9][a-zA-Z0-9_.+-]{0,120}", version), "invalid module version")
        require(not any(module == m or module.startswith(m + "/") or m.startswith(module + "/")
                        for m in modules), "overlapping module roots")
        modules.add(module)
        archive = lock.parent / (module.split("/")[-1] + "@" + version + ".zip")
        require(archive.is_file() and not archive.is_symlink() and archive.stat().st_size <= 32 << 20,
                "expected bounded regular module zip")
        blob = archive.read_bytes()
        require(hashlib.sha256(blob).hexdigest() == entry["sha256"], "module zip integrity mismatch")
        prefix = module + "@" + version + "/"
        with zipfile.ZipFile(io.BytesIO(blob)) as z:
            require(z.infolist(), "empty module zip")
            for member in z.infolist():
                files -= 1
                remaining -= member.file_size
                require(files >= 0 and remaining >= 0, "GOPATH staging limit exceeded")
                path = member.filename
                require(path.startswith(prefix) and len(path) <= 512 and member.orig_filename == path
                        and stat.S_IFMT(member.external_attr >> 16) in (0, stat.S_IFREG)
                        and not re.search(r"[\\:\x00-\x1f]", path), "unsafe module entry")
                parts = path[len(prefix):].split("/")
                require(len(parts) <= 48 and all(part and not part.endswith((" ", "."))
                        and part.lower() not in (".git", ".env", ".npmrc") for part in parts),
                        "unsafe module path")
                target = (dest / "src" / module).joinpath(*parts)
                target.parent.mkdir(parents=True, exist_ok=True)
                with z.open(member) as src, target.open("xb") as out:
                    shutil.copyfileobj(src, out)
                    require(out.tell() == member.file_size, "incomplete module file")


def prepare(args, dest):
    pins, packages, modules = set(), {}, set()
    report = read_json(args.preview, 16 << 20)
    # Explicit external locks replace discovery for that runtime only.
    # Never fall back to unpinned metadata when a lock is missing or invalid.
    if args.gopath_lock:
        stage_gopath(args.gopath_lock, args.repo, dest / "gopath")
    if args.python_lock:
        require(args.wheels, "--python-lock requires --wheels")
        pins.update(python_pins(reviewed_lock(args.python_lock, args.repo)))
        require(pins and all(hashes for _, _, hashes in pins), "hash every external Python pin")
    if args.npm_lock:
        require(args.npm_cache or args.npm_tarballs, "--npm-lock requires --npm-cache or --npm-tarballs")
        add_packages(packages, reviewed_lock(args.npm_lock, args.repo))
    uv_groups = set(args.uv_group)
    uv_sides, uv_dependencies = {}, {}
    for side, file, read in manifests(report, args.repo, args.revision):
        if args.uv_lock and file.name == "uv.lock":
            pins.update(uv_pins(read(str(file)), uv_groups, uv_sides.setdefault(side, set()), uv_dependencies))
        if args.wheels and not args.python_lock and not args.uv_lock and file.match("requirements*.txt"):
            pins.update(python_pins(read(str(file))))
        if ((args.node_modules or args.npm_cache or args.npm_tarballs) and not args.npm_lock
                and file.name in ("package-lock.json", "npm-shrinkwrap.json")):
            add_packages(packages, read(str(file)))
        if args.go_proxy and file.name == "go.mod":
            mod = read(str(file))
            require(b"=>" not in mod, "Go replacements require manual review")
            modules.add((mod, read(str(file.with_name("go.sum")))))

    if args.uv_lock:
        sides = {"base", "head"} if args.revision == "both" else {args.revision}
        require(uv_sides.keys() == sides, "expected a committed uv.lock for each selected revision")
        require(all(found == uv_groups for found in uv_sides.values()),
                "requested uv group not found on each selected revision")
    if args.wheels:
        stage_wheels(pins, args.wheels, dest / "wheels",
                     uv_dependencies=uv_dependencies if args.uv_lock else None)
    if args.node_modules or args.npm_cache or args.npm_tarballs:
        stage_node(packages, args.node_modules, dest / "node_modules", args.npm_cache, args.npm_tarballs)
    if args.go_proxy:
        require(modules, "no pinned Go module found")
        helper = Path(__file__).resolve().with_name("stage-go.sh")
        with tempfile.TemporaryDirectory() as temp:
            for mod, sums in sorted(modules):
                (Path(temp) / "go.mod").write_bytes(mod)
                (Path(temp) / "go.sum").write_bytes(sums)
                subprocess.run(["sh", helper, dest, temp, args.go_proxy], check=True, timeout=90,
                               env={"PATH": os.environ["PATH"], "HOME": temp},
                               stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("preview", type=Path)
    parser.add_argument("output", type=Path)
    parser.add_argument("--repo", type=Path, default=Path.cwd())
    parser.add_argument("--revision", choices=("base", "head", "both"), default="both")
    node = parser.add_mutually_exclusive_group()
    parser.add_argument("--gopath-lock", type=Path, help="reviewed legacy Go module zip list")
    python = parser.add_mutually_exclusive_group()
    python.add_argument("--python-lock", type=Path, help="reviewed hashed requirements outside the checkout")
    python.add_argument("--uv-lock", action="store_true", help="stage committed uv.lock dependencies from --wheels")
    parser.add_argument("--uv-group", action="append", default=[], help="include a locked uv dependency group")
    parser.add_argument("--npm-lock", type=Path, help="reviewed npm lock outside the checkout")
    node.add_argument("--npm-tarballs", type=Path, help="local name-version.tgz archives")
    node.add_argument("--npm-cache", type=Path)
    node.add_argument("--node-modules", type=Path)
    for flag in ("--wheels", "--go-proxy"):
        parser.add_argument(flag, type=Path)
    args = parser.parse_args()
    sources = [s for s in (args.wheels, args.node_modules, args.npm_cache, args.npm_tarballs, args.go_proxy) if s]
    require(not args.uv_lock or args.wheels, "--uv-lock requires --wheels")
    require(not args.uv_group or args.uv_lock, "--uv-group requires --uv-lock")
    require(not (args.gopath_lock and args.go_proxy), "choose either a GOPATH lock or a module proxy")
    require((sources or args.gopath_lock) and all(s.is_dir() and not s.is_symlink() for s in sources),
            "provide reviewed plain dependency directories")
    args.output.mkdir(mode=0o700)
    try:
        prepare(args, args.output.resolve())
    except BaseException:
        # Go normally marks downloaded module directories read-only.
        for folder, _, _ in os.walk(args.output):
            Path(folder).chmod(0o700)
        shutil.rmtree(args.output)
        raise
    print("Prepared offline inputs for the requested runtimes.")


if __name__ == "__main__":
    try:
        main()
    except Invalid as error:
        sys.exit(str(error))
    except (OSError, zipfile.BadZipFile, RuntimeError, tarfile.TarError, zlib.error, EOFError, subprocess.SubprocessError, ValueError, TypeError, KeyError, AttributeError, RecursionError):
        sys.exit("Staging failed. Check the preview, commits, reviewed artifacts and new output path.")
