"""Exercise committed uv locks with synthetic workspace members and real wheels."""
import base64
import hashlib
import importlib.util
import json
import os
from pathlib import Path
import stat
import subprocess
import sys
import tempfile
import unittest
import zipfile

from test_prepare import STAGER, preview


def wheel(folder, name, version, code, requires=""):
    filename = f"{name}-{version}-py3-none-any.whl"
    info = f"{name}-{version}.dist-info/"
    metadata = f"Metadata-Version: 2.1\nName: {name}\nVersion: {version}\n"
    if requires:
        metadata += f"Requires-Dist: {requires}\n"
    files = {f"{name}.py": code, info + "METADATA": metadata,
             info + "WHEEL": "Wheel-Version: 1.0\nGenerator: fixture\nRoot-Is-Purelib: true\nTag: py3-none-any\n"}
    record = []
    with zipfile.ZipFile(folder / filename, "w") as archive:
        for path, text in files.items():
            data = text.encode()
            digest = base64.urlsafe_b64encode(hashlib.sha256(data).digest()).decode().rstrip("=")
            record.append(f"{path},sha256={digest},{len(data)}\n")
            archive.writestr(path, data)
        archive.writestr(info + "RECORD", "".join(record) + info + "RECORD,,\n")
    return folder / filename


def registry(path, dependencies=""):
    name, version, *_ = path.name.split("-")
    digest = hashlib.sha256(path.read_bytes()).hexdigest()
    return f'''
[[package]]
name = "{name.replace("_", "-")}"
version = "{version}"
source = {{ registry = "https://index.invalid/simple" }}
wheels = [{{ url = "https://index.invalid/{path.name}", hash = "sha256:{digest}" }}]
{dependencies}
'''


@unittest.skipUnless(sys.version_info >= (3, 11), "uv lock staging needs tomllib")
class TestUv(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.root = Path(temp.name)
        self.repo = self.root / "repo"
        self.repo.mkdir()
        self.lock = self.repo / "uv.lock"
        self.report = self.root / "preview.json"
        self.wheels = self.root / "wheels"
        self.wheels.mkdir()
        self.client = wheel(self.wheels, "sample_client", "1.0", "from sample_leaf import value\n", "sample-leaf")
        self.leaf = wheel(self.wheels, "sample_leaf", "1.0", "value = 41\n")
        self.extra = wheel(self.wheels, "sample_extra", "1.0", "value = 1\n")
        self.dev = wheel(self.wheels, "sample_check", "1.0", 'raise RuntimeError("never import")\n')
        self.base = self.snapshot(self.content(self.leaf))

    def content(self, leaf):
        return '''
version = 1
revision = 3
[manifest]
members = ["app", "workspace"]
[[package]]
name = "app"
version = "1"
source = { virtual = "." }
dependencies = [{name = "workspace"}]
[package.metadata]
requires-dist = [{name = "workspace"}]
[package.dev-dependencies]
test = [{name = "sample-check"}]

[[package]]
name = "workspace"
version = "1"
source = { editable = "services/workspace" }
dependencies = [{name = "sample-client", extra = ["runtime"]}]
''' + registry(self.client, '''dependencies = [{name = "sample-leaf"}]
[package.optional-dependencies]
runtime = [{name = "sample-extra"}]
''') + registry(leaf) + registry(self.extra) + registry(self.dev)

    def snapshot(self, data):
        self.lock.write_text(data)
        (self.repo / "requirements.txt").write_text("-r unrelated.txt")
        return preview(self.repo, self.report, ["requirements.txt"], ["uv.lock"])

    def compare(self, new):
        self.snapshot(new)
        report = json.loads(self.report.read_bytes())
        report["base"] = self.base
        self.report.write_text(json.dumps(report))

    def stage(self, *args, ok=False):
        output = self.root / ("staged-" + str(len(list(self.root.iterdir()))))
        result = subprocess.run([sys.executable, "-I", STAGER, self.report, output, "--repo", self.repo,
                                 "--wheels", self.wheels, "--uv-lock", *args],
                                capture_output=True, env={"PATH": os.environ["PATH"]}, timeout=15)
        self.assertEqual(result.returncode == 0, ok, result.stderr)
        self.assertEqual(output.exists(), ok)
        self.assertNotIn(b"Traceback", result.stderr)
        self.assertNotIn(str(self.root).encode(), result.stderr)
        self.assertNotIn(b"index.invalid", result.stderr)
        return output / "wheels"

    def test_workspace_and_transitive_import(self):
        self.lock.write_text("dirty checkout")
        output = self.stage(ok=True)
        self.assertEqual({p.name for p in output.iterdir()}, {self.client.name, self.leaf.name, self.extra.name})
        # Only the three synthetic wheels are importable from this temporary path.
        command = """import sys
sys.path[:0] = sys.argv[1:]
import sample_client, sample_extra
print(sample_client.value + sample_extra.value)
"""
        result = subprocess.check_output([sys.executable, "-I", "-B", "-c", command, *output.glob("*.whl")],
                                         cwd=self.root, env={"PATH": os.environ["PATH"]}, timeout=15)
        self.assertEqual(result.strip(), b"42")
        self.stage("--uv-group", "unknown")
        self.assertTrue((self.stage("--uv-group", "test", ok=True) / self.dev.name).is_file())

    @unittest.skipUnless(importlib.util.find_spec("ensurepip"), "Python venv with bundled pip required")
    def test_install_offline(self):
        # Mirror the runtime recipe in a temporary venv. The test constructs
        # every wheel byte above, independent of the developer's environment.
        output = self.stage(ok=True)
        home, target = self.root / "home", self.root / "venv"
        home.mkdir()

        def run(*command):
            result = subprocess.run(command, cwd=home, timeout=45, capture_output=True, check=True,
                                    env={"HOME": str(home), "PATH": os.environ["PATH"],
                                         "PIP_CONFIG_FILE": os.devnull, "PIP_NO_INDEX": "1"})
            return result.stdout.strip()

        run(sys.executable, "-I", "-B", "-m", "venv", target)
        python = target / "bin/python3"
        pip = [python, "-I", "-B", "-m", "pip", "--isolated", "--disable-pip-version-check", "--no-cache-dir"]
        run(*pip, "install", "--no-index", "--no-deps", "--only-binary=:all:", *output.glob("*.whl"))
        run(*pip, "check")
        command = "import sample_client, sample_extra; print(sample_client.value + sample_extra.value)"
        self.assertEqual(run(python, "-I", "-B", "-c", command), b"42")

    def test_incomplete_edge_cannot_borrow_a_wheel(self):
        self.compare(self.content(self.leaf).replace('dependencies = [{name = "sample-leaf"}]', ''))
        self.stage()
        self.stage("--revision", "head")
        self.stage("--revision", "base", ok=True)

    def test_bad_wheel_structure_even_when_hash_matches(self):
        original = self.leaf.read_bytes()
        marker = self.root / "untouched"
        marker.write_text("keep")
        link = zipfile.ZipInfo("linked")
        link.external_attr = (stat.S_IFLNK | 0o777) << 16
        for entry in ("../../untouched", "/absolute.py", "x\\outside.py", "extra.dist-info/METADATA", link):
            with self.subTest(entry=entry):
                self.leaf.write_bytes(original)
                with zipfile.ZipFile(self.leaf, "a") as archive:
                    archive.writestr(entry, "../../untouched")
                self.snapshot(self.content(self.leaf))
                self.stage()
                self.assertEqual(marker.read_text(), "keep")
        # Re-labeling a distribution must not satisfy a different pin.
        self.leaf.write_bytes(self.extra.read_bytes())
        self.snapshot(self.content(self.leaf))
        self.stage()

    def test_two_revisions(self):
        other = wheel(self.wheels, "sample_leaf", "2.0", "value = 64\n")
        self.compare(self.content(other))
        self.stage()
        for side, selected, excluded in [("base", self.leaf, other), ("head", other, self.leaf)]:
            output = self.stage("--revision", side, ok=True)
            self.assertEqual((output / selected.name).read_bytes(), selected.read_bytes())
            self.assertFalse((output / excluded.name).exists())

    def test_missing_dependency_on_one_side_cannot_use_other_lock(self):
        self.compare(self.content(self.leaf).replace(registry(self.leaf), ""))
        self.stage()
        self.stage("--revision", "head")
        self.stage("--revision", "base", ok=True)
        report = json.loads(self.report.read_bytes())
        report["head_project"]["lockfiles"] = []
        self.report.write_text(json.dumps(report))
        self.stage()

    def test_exact_archive_name_and_hash_per_revision(self):
        lock = self.content(self.leaf)
        self.compare(lock.replace(self.leaf.name, self.leaf.name.replace("py3", "py2")))
        self.stage()
        digest = hashlib.sha256(self.leaf.read_bytes()).hexdigest()
        self.compare(lock.replace(digest, "0" * 64))
        self.stage()
        self.stage("--revision", "base", ok=True)
        self.leaf.unlink()
        self.stage("--revision", "base")
        self.leaf.symlink_to(self.extra)
        self.stage("--revision", "base")

    def test_empty_and_cyclic_graphs(self):
        self.snapshot('version = 1\n[[package]]\nname = "project"\nsource = {virtual = "."}\n')
        self.assertEqual(list(self.stage(ok=True).iterdir()), [])
        lock = self.content(self.leaf)
        self.snapshot(lock.replace('dependencies = [{name = "sample-leaf"}]',
                                   'dependencies = [{name = "workspace"}, {name = "sample-leaf"}]'))
        self.assertEqual(len(list(self.stage(ok=True).iterdir())), 3)
        self.snapshot(lock.replace('dependencies = [{name = "sample-leaf"}]',
                                   'dependencies = [' + '{name = "sample-leaf"},' * 8193 + ']'))
        self.stage()

    def test_unsupported_resolution_and_malformed_sources(self):
        lock = self.content(self.leaf)
        for invalid in (lock + registry(self.leaf), lock.replace("services/workspace", "../outside"),
                        lock.replace('["app", "workspace"]', '["app", "unlisted"]'),
                        lock.replace('dependencies = [{name = "workspace"}]', 'dependencies = []'),
                        lock.replace('extra = ["runtime"]', 'extra = ["missing"]'),
                        lock.replace('extra = ["runtime"]', 'marker = "python_version"'),
                        lock.replace('name = "sample-leaf"}', 'name = "sample-leaf", version = "2"}'),
                        lock.replace("registry =", "git ="), lock.replace("sha256:", "md5:"),
                        lock.replace("version = 1", "version = 2"), "bad-toml",
                        lock.replace(self.leaf.name, "outside%2F" + self.leaf.name)):
            with self.subTest(i=len(invalid)):
                self.snapshot(invalid)
                self.stage()
