"""Run only synthetic scripts and modules in isolated temporary directories."""
import json
import os
from pathlib import Path
import stat
import subprocess
import sys
import tempfile
import unittest

RECORDER = Path(__file__).resolve().with_name("record.py")


@unittest.skipUnless(os.name == "posix", "private capture uses POSIX file modes")
class TestRecorder(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.root = Path(temp.name)
        self.out = self.root / "calls.jsonl"
        self.write("ops.py", """def update(first, /, n=2, *rest, mode="abc", **options):
    if type(first) is list:
        first.append(9)
""")

    def write(self, filename, source):
        (self.root / filename).write_text(source, encoding="utf8")

    def invoke(self, *args):
        return subprocess.run([sys.executable, "-I", "-B", str(RECORDER), "--output", str(self.out), *args],
                              cwd=self.root, capture_output=True, text=True, timeout=10)

    def rows(self):
        return [json.loads(line) for line in self.out.read_bytes().splitlines()]

    def test_script_allowlist_and_mutation(self):
        self.write("run.py", """import sys
from ops import update as selected
def update(arg):
    pass
update("different function")
selected([1], 4, "more", mode="custom", flag=True)
selected([1], 4, "more", mode="custom", flag=True)
selected(sys.argv[1])
""")
        result = self.invoke("--target", "ops.py:update", "run.py", "--sample")
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(stat.S_IMODE(self.out.stat().st_mode), 0o600)
        self.assertEqual(self.rows(), [
            dict(path="ops.py", function="update", args=[[1], 4, "more"],
                 kwargs={"mode": "custom", "flag": True}),
            dict(path="ops.py", function="update", args=["--sample", 2], kwargs={"mode": "abc"}),
        ])
        self.assertNotIn("custom", result.stderr)
        self.assertIn("Recorded 2", result.stderr)

    def test_module_invalid_inputs_and_limit(self):
        self.write("demo.py", """from ops import update
cycle = []
cycle.append(cycle)
shared = []
for value in ((1,), {1: 2}, float("nan"), b"abc", "x"*4097, cycle, object()):
    update(value)
update(shared, shared)
update("é")
update(42)
""")
        result = self.invoke("--target", "ops.py:update", "--limit", "1", "--module", "demo")
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertIn("skipped 8", result.stderr)
        self.assertEqual([row["args"] for row in self.rows()], [["é", 2]])

    def test_fail_before_running_command(self):
        self.write("run.py", 'open("ran", "w").close()')
        for args in ([], ["--target", "../ops.py:update"], ["--target", "ops.py:update", "--limit", "1025"]):
            self.assertEqual(self.invoke(*args, "run.py").returncode, 2)
        self.assertFalse(self.out.exists())
        self.out.write_text("original")
        self.assertEqual(self.invoke("--target", "ops.py:update", "run.py").returncode, 2)
        self.assertEqual(self.out.read_text(), "original")
        self.out.unlink()
        self.out.symlink_to("missing")
        self.assertEqual(self.invoke("--target", "ops.py:update", "run.py").returncode, 2)
        self.assertFalse((self.root / "missing").exists())
        self.assertFalse((self.root / "ran").exists())

    def test_preserves_exit_code(self):
        self.write("run.py", "from ops import update\nupdate(1)\nraise SystemExit(7)")
        self.assertEqual(self.invoke("--target", "ops.py:update", "run.py").returncode, 7)
        self.assertEqual(len(self.rows()), 1)


if __name__ == "__main__":
    unittest.main()
