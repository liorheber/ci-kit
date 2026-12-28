"""Offline synthetic cache entries and conflicting lock revisions."""
import base64
import hashlib
import io
import json
from pathlib import Path
import subprocess
import sys
import tarfile
import tempfile
import unittest

from test_prepare import STAGER, preview


class TestCache(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.root = Path(temp.name)
        self.repo = self.root / "repo"
        self.repo.mkdir()
        self.cache = self.root / "_cacache"
        self.report = self.root / "preview.json"
        self.output = self.root / "output"

    def entry(self, extra=None, version="1"):
        buffer = io.BytesIO()
        with tarfile.open(fileobj=buffer, mode="w:gz") as archive:
            for name, payload in (("package/package.json", json.dumps({"version": version}).encode()),
                                  ("package/lib/index.js", b"throw Error('never run')")):
                item = tarfile.TarInfo(name)
                item.size = len(payload)
                archive.addfile(item, io.BytesIO(payload))
            if extra:
                archive.addfile(extra)
        blob = buffer.getvalue()
        digest = hashlib.sha512(blob).digest()
        key = digest.hex()
        cache_file = self.cache / "content-v2" / "sha512" / key[:2] / key[2:4] / key[4:]
        cache_file.parent.mkdir(parents=True, exist_ok=True)
        cache_file.write_bytes(blob)
        (self.repo / "package-lock.json").write_text(json.dumps({
            "lockfileVersion": 3, "packages": {"node_modules/@demo/lib": {
                "version": version, "integrity": "sha512-" + base64.b64encode(digest).decode()}}}))
        sha = preview(self.repo, self.report, [], ["package-lock.json"])
        return cache_file, sha

    def run_stage(self, *args, ok=False):
        result = subprocess.run([sys.executable, "-I", STAGER, self.report, self.output,
                                 "--repo", self.repo, *args], capture_output=True)
        self.assertEqual(result.returncode == 0, ok, result.stderr)
        self.assertEqual(self.output.exists(), ok)
        self.assertNotIn(str(self.root).encode(), result.stderr)

    def test_external_locks_and_flat_archives(self):
        blob, _ = self.entry()
        archive = self.root / "lib-1.tgz"
        archive.write_bytes(blob.read_bytes())
        npm = self.root / "reviewed.json"
        npm.write_bytes((self.repo / "package-lock.json").read_bytes())
        # Manifest-only projects need a complete external selection.
        (self.repo / "package-lock.json").unlink()
        preview(self.repo, self.report, [], [])
        wheel = self.root / "demo-1-py3-none-any.whl"
        wheel.write_bytes(b"fixture")
        lock = self.root / "requirements.txt"
        args = ("--wheels", self.root, "--python-lock", lock,
                "--npm-tarballs", self.root, "--npm-lock", npm)
        lock.write_text("demo==1")
        self.run_stage(*args)
        lock.write_text("demo==1 --hash=sha256:" + hashlib.sha256(wheel.read_bytes()).hexdigest())
        archive.write_bytes(b"wrong")
        self.run_stage(*args)
        archive.unlink()
        archive.symlink_to(blob)
        self.run_stage(*args)
        archive.unlink()
        archive.write_bytes(blob.read_bytes())
        inner = self.repo / "lock"
        inner.write_bytes(npm.read_bytes())
        self.run_stage(*args[:-1], inner)
        self.run_stage(*args, ok=True)
        self.assertTrue((self.output / "node_modules/@demo/lib/lib/index.js").is_file())
        self.assertTrue((self.output / "wheels" / wheel.name).is_file())

    def test_integrity_and_links(self):
        f, _ = self.entry()
        original = f.read_bytes()
        f.write_bytes(original + b"changed")
        self.run_stage("--npm-cache", self.cache)
        f.unlink()
        f.symlink_to(self.report)
        self.run_stage("--npm-cache", self.cache)
        f.unlink()
        f.write_bytes(original)
        self.run_stage("--npm-cache", self.cache, ok=True)
        self.assertTrue((self.output / "node_modules/@demo/lib/lib/index.js").is_file())

    def test_untrusted_archive(self):
        for path in ("package/../../file", "package/node_modules/extra", "package/.npmrc",
                     "package/lib/index.js", "/absolute", "package/link"):
            with self.subTest(path=path):
                item = tarfile.TarInfo(path)
                if path.endswith("/link"):
                    item.type = tarfile.SYMTYPE
                    item.linkname = "../elsewhere"
                self.entry(item)
                self.run_stage("--npm-cache", self.cache)

    def test_per_revision(self):
        _, base = self.entry()
        self.entry(version="2")
        report = json.loads(self.report.read_text())
        report["base"] = base
        self.report.write_text(json.dumps(report))
        self.run_stage("--npm-cache", self.cache)
        for side, version in (("base", "1"), ("head", "2")):
            self.output = self.root / side
            self.run_stage("--npm-cache", self.cache, "--revision", side, ok=True)
            data = json.loads((self.output / "node_modules/@demo/lib/package.json").read_bytes())
            self.assertEqual(data["version"], version)

    def test_hashed_requirements(self):
        self.cache.mkdir()
        wheel = self.cache / "demo-1-py3-none-any.whl"
        wheel.write_bytes(b"changed")
        digest = hashlib.sha256(b"wheel").hexdigest()
        (self.repo / "requirements.txt").write_text(
            "demo==1 " + chr(92) + "\n --hash=sha256:" + digest + " # Linux\n")
        preview(self.repo, self.report, ["requirements.txt"], [])
        self.run_stage("--wheels", self.cache)
        wheel.write_bytes(b"wheel")
        self.run_stage("--wheels", self.cache, ok=True)
