"""Exercise Go dependency staging using an invented module and a local file proxy."""
import json
import os
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile
import unittest
import zipfile

from test_prepare import STAGER, preview

STAGE = Path(__file__).resolve().with_name("stage-go.sh")


@unittest.skipUnless(shutil.which("go") and shutil.which("sh"), "requires Go and sh")
class TestOfflineStage(unittest.TestCase):
    def test_stage(self):
        with tempfile.TemporaryDirectory() as work:
            root = Path(work)
            proxy = root / "proxy"
            name = "example.invalid/units"
            versions = proxy / name / "@v"
            versions.mkdir(parents=True)
            manifest = f"module {name}\n\ngo 1.22\n"
            (versions / "v1.0.0.info").write_text(json.dumps({
                "Version": "v1.0.0", "Time": "2023-01-01T00:00:00Z"}))
            (versions / "v1.0.0.mod").write_text(manifest)
            with zipfile.ZipFile(versions / "v1.0.0.zip", "w") as archive:
                archive.writestr(f"{name}@v1.0.0/go.mod", manifest)
                archive.writestr(f"{name}@v1.0.0/units.go", "package units\nconst Limit = 3\n")
            repo = root / "example"
            repo.mkdir()
            (repo / "go.mod").write_text(f"module example.invalid/client\n\ngo 1.22\n\nrequire {name} v1.0.0\n")
            (repo / "client.go").write_text(f'package client\nimport "{name}"\nconst Max = units.Limit\n')
            env = dict(os.environ, GOENV="off", GOTOOLCHAIN="local", GOWORK="off",
                       GOSUMDB="off", GOMODCACHE=str(root / "original"),
                       GONOPROXY="none", GOPROXY=proxy.as_uri(), GOVCS="*:off")
            try:
                subprocess.run(["go", "mod", "download", name], cwd=repo, env=env, check=True)
                inputs = root / "inputs"
                inputs.mkdir()
                command = ["sh", str(STAGE), str(inputs), str(repo), str(proxy)]
                subprocess.run(command, check=True, env=env)
                env.update(GOPROXY="off", GOMODCACHE=str(inputs / "gomodcache"))
                subprocess.run(["go", "build", "-mod=readonly", "."], cwd=repo, env=env, check=True)
                report = root / "plan.json"
                preview(repo, report, ["go.mod"], ["go.sum"])
                automated = root / "automated"
                subprocess.run([sys.executable, "-I", STAGER, report, automated, "--repo", repo,
                                "--go-proxy", proxy], env=env, check=True)
                self.assertTrue((automated / "gomodcache" / (name + "@v1.0.0") / "units.go").is_file())
                (repo / "go.sum").write_text("")
                self.assertNotEqual(subprocess.run(command, env=env, capture_output=True).returncode, 0)
                self.assertEqual((repo / "go.sum").read_text(), "")
            finally:
                for folder, _, _ in os.walk(root):
                    Path(folder).chmod(0o700)


class LegacyStage(unittest.TestCase):
    def test_go_zip(self):
        import hashlib
        with tempfile.TemporaryDirectory() as work:
            root = Path(work)
            repo = root / "example"
            repo.mkdir()
            plan = root / "preview.json"
            preview(repo, plan, [], [])
            lock = root / "lock.json"
            inputs = root / "inputs"
            module = "example.org/utils"
            record = dict(module=module, version="v1.2.3")
            path = root / "utils@v1.2.3.zip"

            def stage(entries, ok=False):
                lock.write_text(json.dumps(entries))
                result = subprocess.run([sys.executable, "-I", STAGER, plan, inputs, "--repo", repo,
                                         "--gopath-lock", lock], capture_output=True)
                self.assertEqual(result.returncode == 0, ok, result.stderr)
                self.assertEqual(inputs.exists(), ok)

            for file in ("../oops", "/oops", ".git/config", "utils.go"):
                with zipfile.ZipFile(path, "w") as z:
                    z.writestr(module + "@v1.2.3/" + file, "package utils")
                record["sha256"] = hashlib.sha256(path.read_bytes()).hexdigest()
                if file != "utils.go":
                    stage([record])
            stage([record, record])
            stage([dict(record, sha256="0"*64)])
            stage([record], ok=True)
            self.assertEqual((inputs / "gopath/src" / module / "utils.go").read_text(), "package utils")
