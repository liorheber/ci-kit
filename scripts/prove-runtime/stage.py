"""Prepare offline build inputs for both commits from a trusted prove preview."""
import argparse
import json
import os
from pathlib import Path
import re
import shutil
import subprocess
import sys
import tempfile


class Invalid(Exception):
    pass


def require(ok, message):
    if not ok:
        raise Invalid(message)


def read_json(file, limit=4 << 20):
    require(file.is_file() and not file.is_symlink() and file.stat().st_size <= limit,
            "expected a bounded regular JSON file")
    return json.loads(file.read_bytes())


def manifests(report, repo):
    require(report["command"] == "prove" and report["status"] == "preview", "expected prove --dry-run --json")
    remaining = 16 << 20

    def git(*args):
        return subprocess.run(["git", "--literal-pathspecs", *args], cwd=repo,
                              env={"PATH": os.environ["PATH"], "GIT_ALLOW_PROTOCOL": "",
                                   "GIT_NO_LAZY_FETCH": "1", "GIT_NO_REPLACE_OBJECTS": "1"},
                              capture_output=True, check=True, timeout=15).stdout

    for side in ("base", "head"):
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
            yield Path(name), read


def stage_wheels(pins, wheelhouse, dest):
    def normalize(name):
        return re.sub("[-_.]+", "-", name.lower())

    needed = {normalize(name): set() for name, _ in pins}
    for name, version in pins:
        needed[normalize(name)].add(version)
    require(needed and all(len(versions) == 1 for versions in needed.values()),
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
        shutil.copyfile(wheel, dest / wheel.name)
        staged.add(name)
    require(staged == needed.keys(), "missing pinned wheel")


def stage_node(packages, source, dest):
    def exclude(directory, entries):
        for name in entries:
            if name != "node_modules":
                file = Path(directory) / name
                require(not file.is_symlink() and (file.is_dir() or file.is_file()),
                        "expected plain files inside Node packages")
                require(name not in (".git", ".npmrc", ".env"), "unexpected Node package metadata")
        return {"node_modules"}

    require(packages, "no supported locked Node dependencies")
    for relative, (version, optional) in sorted(packages.items()):
        # Only npm's node_modules paths, including scopes and nested packages.
        require(len(relative) <= 512 and re.fullmatch(
            r"node_modules/(?:@[A-Za-z0-9_.-]+/)?[a-zA-Z0-9_][a-zA-Z0-9_.-]*"
            r"(?:/node_modules/(?:@[A-Za-z0-9_.-]+/)?[a-zA-Z0-9_][a-zA-Z0-9_.-]*)*", relative),
            "unsupported npm dependency path")
        path = Path(relative).relative_to("node_modules")
        package = source
        for part in path.parts:
            package /= part
            require(not package.is_symlink(), "linked Node packages are unsupported")
        if optional and not package.exists():
            continue
        require(read_json(package / "package.json")["version"] == version,
                "installed Node package does not match lock")
        shutil.copytree(package, dest / path, ignore=exclude)


def prepare(args, dest):
    pins, packages, modules = set(), {}, set()
    report = read_json(args.preview, 16 << 20)
    for file, read in manifests(report, args.repo):
        if args.wheels and file.match("requirements*.txt"):
            for line in read(str(file)).decode().splitlines():
                line = line.partition("#")[0].strip()
                if line:
                    pin = re.fullmatch(r"([a-zA-Z0-9_.-]+)==([a-zA-Z0-9_.+!-]+)", line)
                    require(pin, "expected one exact Python pin per line")
                    pins.add(pin.groups())
        if args.node_modules and file.name in ("package-lock.json", "npm-shrinkwrap.json"):
            lock = json.loads(read(str(file)))
            require(lock["lockfileVersion"] in (2, 3), "expected an npm lock v2 or v3")
            for key, entry in lock["packages"].items():
                if not key:
                    continue
                require(not entry.get("link") and isinstance(entry.get("version"), str),
                        "expected versioned Node packages without links")
                version = entry["version"]
                old, optional = packages.get(key, (version, True))
                require(old == version, "conflicting Node versions across projects or revisions")
                packages[key] = (version, optional and entry.get("optional") is True)
        if args.go_proxy and file.name == "go.mod":
            mod = read(str(file))
            require(b"=>" not in mod, "Go replacements require manual review")
            modules.add((mod, read(str(file.with_name("go.sum")))))

    if args.wheels:
        stage_wheels(pins, args.wheels, dest / "wheels")
    if args.node_modules:
        stage_node(packages, args.node_modules, dest / "node_modules")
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
    for flag in ("--wheels", "--node-modules", "--go-proxy"):
        parser.add_argument(flag, type=Path)
    args = parser.parse_args()
    sources = [s for s in (args.wheels, args.node_modules, args.go_proxy) if s]
    require(sources and all(s.is_dir() and not s.is_symlink() for s in sources),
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
    except (OSError, subprocess.SubprocessError, ValueError, TypeError, KeyError, AttributeError, RecursionError):
        sys.exit("Staging failed. Check the preview, commits, reviewed artifacts and new output path.")
