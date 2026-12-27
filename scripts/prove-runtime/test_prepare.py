"""Verify automatic staging with isolated, disposable Git objects."""
import json
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest


STAGER = Path(__file__).resolve().with_name("stage.py")


def preview(repo, output, manifests, locks):
    def git(*args):
        return subprocess.check_output(["git", *args], cwd=repo).strip().decode()
    git("init", "-q")
    git("add", ".")
    # Create objects without touching a branch or needing Git identity config.
    sha = git("-c", "user.name=Case", "-c", "user.email=case@example.invalid",
              "commit-tree", git("write-tree"), "-m", "case")
    plan = dict(truncated=False, manifests=manifests, lockfiles=locks)
    output.write_text(json.dumps(dict(command="prove", status="preview", base=sha, head=sha,
                                      base_project=plan, head_project=plan)))
    return sha


class TestPrepare(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.root = Path(temp.name)
        self.repo = self.root / "repo"
        self.wheels = self.root / "wheels"
        self.modules = self.root / "node_modules"
        self.inputs = self.root / "staged"
        self.report = self.root / "preview.json"
        self.dep = self.modules / "@example" / "dep"
        self.dep.mkdir(parents=True)
        self.wheels.mkdir()
        self.repo.mkdir()
        (self.dep / "package.json").write_text(json.dumps({"version": "1", "scripts": {"preinstall": "exit 1"}}))
        (self.dep / "node_modules").mkdir()
        (self.dep / "node_modules" / "extra").mkdir()
        (self.modules / "unrelated").mkdir()
        self.wheel = "Example_library-1.2-py3-none-any.whl"
        (self.wheels / self.wheel).write_text("example")
        (self.wheels / "unrelated-1-py3-none-any.whl").write_text("other")
        self.requirements = self.repo / "requirements.txt"
        self.requirements.write_text("example-library==1.2 # only this pin\n")
        self.lock = self.repo / "package-lock.json"
        self.lock.write_text(json.dumps({"lockfileVersion": 3, "packages": {
            "": {}, "node_modules/@example/dep": {"version": "1"}}}))
        self.base = self.snapshot()

    def snapshot(self):
        return preview(self.repo, self.report, ["requirements.txt"], ["package-lock.json"])

    def stage(self, success=False):
        result = subprocess.run([sys.executable, "-I", STAGER, self.report, self.inputs, "--repo",
                                 self.repo, "--wheels", self.wheels, "--node-modules", self.modules],
                                capture_output=True)
        self.assertEqual(result.returncode == 0, success, result.stderr)
        self.assertEqual(self.inputs.exists(), success)
        self.assertNotIn(str(self.root).encode(), result.stderr)

    def test_locked_only(self):
        self.requirements.write_text("--bad-working-tree\n")
        self.lock.unlink()
        self.stage(True)
        self.assertEqual([w.name for w in (self.inputs / "wheels").iterdir()], [self.wheel])
        modules = self.inputs / "node_modules"
        self.assertEqual([p.relative_to(modules).as_posix() for p in modules.rglob("*") if p.is_file()],
                         ["@example/dep/package.json"])
        self.assertFalse((modules / "@example" / "dep" / "node_modules").exists())
        self.assertFalse((modules / "unrelated").exists())

    def test_conflicting_revisions(self):
        self.requirements.write_text("example-library==2.0")
        self.snapshot()
        report = json.loads(self.report.read_bytes())
        report["base"] = self.base
        self.report.write_text(json.dumps(report))
        self.stage()

    def test_missing_or_ambiguous_wheel(self):
        other = self.wheels / self.wheel.replace("py3", "py2")
        other.write_text("second candidate")
        self.stage()
        other.unlink()
        (self.wheels / self.wheel).unlink()
        self.stage()

    def test_unsupported_or_linked(self):
        self.requirements.write_text("-r ../outside.txt\n")
        self.snapshot()
        self.stage()
        self.requirements.unlink()
        self.requirements.symlink_to("../outside.txt")
        self.snapshot()
        self.stage()

    def test_unsafe_or_mismatched_node(self):
        (self.dep / "linked").symlink_to(self.wheels)
        self.stage()
        (self.dep / "linked").unlink()
        (self.dep / "package.json").write_text('{"version":"2"}')
        self.stage()
        self.lock.write_text(json.dumps({"lockfileVersion": 3, "packages": {
            "node_modules/../outside": {"version": "1"}}}))
        self.snapshot()
        self.stage()

    def test_truncated_plan(self):
        report = json.loads(self.report.read_bytes())
        report["head_project"]["truncated"] = True
        self.report.write_text(json.dumps(report))
        self.stage()
