"""Invented reports only. Never run Docker, ci-kit or an enrolled project."""
import base64
import json
import os
from pathlib import Path
import subprocess
import tempfile
import unittest
from unittest.mock import patch

import shadow

IMAGE = "sha256:" + "c" * 64
ROW = {"base": "a" * 40, "head": "b" * 40, "control": True}


def report(argv, data=None, timeout=120):
    call = dict(path="demo.py", function="fee", args=["private"])
    raw = json.dumps(call).encode()
    token = base64.urlsafe_b64encode(raw).rstrip(b"=").decode()
    change = dict(path=call["path"], function=call["function"],
                  input=dict(args=call["args"], source="recorded" if data else "generated"),
                  before=dict(kind="return", value=1), after=dict(kind="return", value=2),
                  replay="ci-kit " + " ".join(argv) + " --replay " + token)
    return 1, dict(command="prove", base_image=argv[2], head_image=argv[-1] if "--head-sandbox" in argv else argv[2],
                   base=argv[4], head=argv[6], status="changed", compared=1, changes=[change])


class TestShadow(unittest.TestCase):
    def test_selection_time_includes_abstentions(self):
        row = dict(ROW, selection_ms=117000, proposal_count=0)
        with tempfile.TemporaryDirectory() as tmp:
            index = Path(tmp) / "index"
            index.write_text(json.dumps(row))
            self.assertEqual(shadow.cohort(index), [row])
            for bad in (dict(row, selection_ms=True), dict(row, selection_ms=0),
                        dict(row, proposal_count=-1), dict(row, proposal_count=False),
                        dict(ROW, selection_ms=1), dict(ROW, proposal_count=0)):
                index.write_text(json.dumps(bad))
                with self.assertRaises(ValueError):
                    shadow.cohort(index)
            index.write_text(json.dumps(row) + "\n" + json.dumps(dict(ROW, head="d"*40)))
            with self.assertRaises(ValueError):
                shadow.cohort(index)
        with self.assertRaises(ValueError):
            shadow.summarize([row], IMAGE, report)
        with self.assertRaises(ValueError):
            shadow.summarize([row], IMAGE, report, read_proposals=lambda _: b"unexpected")
        with patch("shadow.time.monotonic", side_effect=[1, 4, 5, 6]):
            result = shadow.summarize([row], IMAGE, report, read_proposals=lambda _: b"")
        self.assertEqual(result["charged_p50_ms"], 3000)
        self.assertEqual(result["with_selection_p50_ms"], 120000)
        self.assertEqual(result["with_selection_p95_ms"], 120000)
        self.assertEqual(result["with_selection_at_least_120s"], 1)
        self.assertIsNone(shadow.summarize([ROW], IMAGE, report)["with_selection_p50_ms"])

    def test_proposals_only_on_initial_comparison(self):
        secret = b'{"path":"demo.py","function":"fee","args":["private"]}\n'
        control = dict(ROW, base=ROW["head"], head="d" * 40)
        seen = []

        def execute(argv, data=None, timeout=120, *, proposals=None):
            seen.append((data, proposals))
            code, result = report(argv, data)
            if proposals:
                result["proposals_loaded"] = shadow.Number("1")
                result["sources"] = shadow.decode('{"proposed":1}')
                result["changes"][0]["input"]["source"] = "proposed"
            return code, result

        result = shadow.summarize([ROW, control], IMAGE, execute,
                                  read_proposals=lambda r: secret if r == ROW else b"")
        self.assertEqual([p for _, p in seen], [secret, None, None, None])
        self.assertEqual([d is not None for d, _ in seen], [False, True, False, True])
        self.assertEqual(result["prs_with_proposals"], 1)
        self.assertEqual(result["proposals_loaded"], 1)
        self.assertEqual(result["proposed_compared"], 1)
        self.assertEqual(result["verified_replays"], 2)
        self.assertEqual(result["verified_proposed_replays"], 1)
        self.assertNotIn("private", json.dumps(result))
        with patch("shadow.subprocess.run") as run:
            run.return_value = subprocess.CompletedProcess([], 0, stdout=b'{"compared":1}')
            shadow.runner("/trusted/ci-kit", "/repo", "/tmp")(["prove"], proposals=secret)
            args, opts = run.call_args
            self.assertEqual(args[0][-2:], ["--proposals", "/dev/stdin"])
            self.assertNotIn("--recorded-only", args[0])
            self.assertNotIn("private", str(args))
            self.assertEqual(opts["input"], secret)

    def test_proposals_must_load_before_comparison(self):
        for actual in (0, 1, 3, True, "2"):
            def execute(argv, *, proposals):
                _, result = report(argv)
                return 0, dict(result, changes=[], status="unchanged", proposals_loaded=actual)
            result = shadow.summarize([ROW], IMAGE, execute, read_proposals=lambda _: b"one\n\ntwo\n")
            self.assertEqual(result["unresolved_controls"], 1)
            self.assertEqual(result["failure"], 1)

    def test_only_verified_proposals_count(self):
        def execute(argv, data=None, timeout=120, *, proposals=None):
            code, result = report(argv, data)
            if proposals:
                result["proposals_loaded"] = shadow.Number("1")
                result["sources"] = {"proposed": count}
                result["changes"][0]["input"]["source"] = "proposed"
            else:
                result["changes"][0]["after"]["value"] = 42
            return code, result

        count = 1
        result = shadow.summarize([ROW], IMAGE, execute, read_proposals=lambda _: b"private")
        self.assertEqual(result["failed_replays"], 1)
        self.assertEqual(result["verified_proposed_replays"], 0)
        for count in (True, "1", -1, 0, 2):
            result = shadow.summarize([ROW], IMAGE, execute, read_proposals=lambda _: b"private")
            self.assertEqual(result["failure"], 1)
            self.assertEqual(result["proposed_compared"], 0)

    def test_archive_requires_regular_private_files_for_every_pair(self):
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp).resolve()
            repo, archive = root / "repo", root / "archive"
            repo.mkdir()
            archive.mkdir()
            path = archive / (ROW["base"] + "-" + ROW["head"] + ".jsonl")
            path.write_bytes(b"")
            with shadow.archive(archive, repo, [ROW]) as read:
                self.assertEqual(read(ROW), b"")
            with self.assertRaises(FileNotFoundError), shadow.archive(
                    archive, repo, [ROW, dict(ROW, head="d" * 40)]):
                self.fail("missing pair must abort preflight")
            alias = root / "alias"
            alias.symlink_to(archive)
            for bad in (alias, repo, Path("relative")):
                with self.assertRaises(ValueError), shadow.archive(bad, repo, [ROW]):
                    self.fail("unsafe directory")
            with path.open("wb") as stream:
                stream.truncate((8 << 20) + 1)
            with self.assertRaises(ValueError), shadow.archive(archive, repo, [ROW]):
                self.fail("oversized file")
            target = root / "private"
            target.write_bytes(b"private")
            path.unlink()
            for create in (lambda: path.symlink_to(target), lambda: os.link(target, path),
                           lambda: os.mkfifo(path)):
                create()
                with self.assertRaises(ValueError), shadow.archive(archive, repo, [ROW]):
                    self.fail("unsafe proposal file")
                path.unlink()
            path.write_bytes(b"example")
            with shadow.archive(archive, repo, [ROW]) as read:
                self.assertEqual(read(ROW), b"example")
                path.unlink()
                path.symlink_to(target)
                with self.assertRaises(OSError):
                    read(ROW)

    def test_dirty_checkout(self):
        with tempfile.TemporaryDirectory() as temp:
            repo = Path(temp).resolve() / "repo"
            subprocess.run(["git", "init", "-q", str(repo)], env=shadow.child_env(temp), check=True)
            shadow.clean_checkout(repo, temp)
            (repo / "private").write_bytes(b"example")
            with self.assertRaises(ValueError):
                shadow.clean_checkout(repo, temp)
            subprocess.run(["git", "add", "private"], cwd=repo, env=shadow.child_env(temp), check=True)
            with self.assertRaises(ValueError):
                shadow.clean_checkout(repo, temp)

    def test_replay_private(self):
        result = shadow.summarize([ROW], IMAGE, report)
        self.assertEqual(result["verified_replays"], 1)
        self.assertEqual(result["control_noise"], 1)
        self.assertNotIn("private", json.dumps(result))
        self.assertNotIn(ROW["base"], json.dumps(result))
        with patch("shadow.subprocess.run") as execute:
            execute.return_value = subprocess.CompletedProcess([], 0, stdout=b'{"compared":1}')
            shadow.runner("/trusted/ci-kit", "/repo", "/tmp")(["prove", "--sandbox", IMAGE], b"private")
            args, opts = execute.call_args
            self.assertNotIn("private", args[0])
            self.assertIn("/dev/stdin", args[0])
            self.assertEqual(opts["input"], b"private")
            self.assertEqual(opts["stderr"], subprocess.DEVNULL)
            self.assertEqual(opts["env"]["GIT_ALLOW_PROTOCOL"], "")

    def test_reject_untrusted_text_and_different_replay(self):
        def tamper(argv, data=None, timeout=120):
            code, r = report(argv, data)
            if data:
                r["changes"][0]["after"]["value"] = 99
            else:
                r["compared"] = 2
                c = r["changes"][0]
                r["changes"].append(dict(c, replay=c["replay"] + " --trust"))
            return code, r
        result = shadow.summarize([ROW], IMAGE, tamper)
        self.assertEqual(result["failed_replays"], 2)
        self.assertEqual(result["noisy_controls"], 1)
        self.assertEqual(result["verified_replays"], 0)

    def test_exact_numbers(self):
        argv = ["prove", "--sandbox", IMAGE, "--base", ROW["base"], "--head", ROW["head"]]
        _, r = report(argv)
        change = r["changes"][0]
        change["before"]["value"] = shadow.decode("0")
        change["after"]["value"] = shadow.decode("-0")
        shadow.checked_case(change, argv)
        self.assertNotEqual(shadow.evidence(change["before"]), shadow.evidence(change["after"]))
        for value in ('"0"', "false", "0.0", "1e-1000"):
            self.assertNotEqual(shadow.evidence(shadow.decode(value)), shadow.evidence(shadow.decode("0")))

    def test_layout_is_pinned_on_initial_and_replay(self):
        prefix = "example.org/team/project"
        layout = ["--go-import", prefix, "--resolve-js"]

        def check(argv, data=None, timeout=120):
            self.assertEqual(argv[-3:], layout)
            code, r = report(argv[:-3], data)
            r["changes"][0]["replay"] += " " + " ".join(layout)
            return code, r

        def tamper(argv, data=None, timeout=120):
            code, r = check(argv, data, timeout)
            if data:
                r["changes"][0]["replay"] = r["changes"][0]["replay"].removesuffix(" --resolve-js")
            return code, r

        for fn, verified in [(check, 1), (tamper, 0)]:
            result = shadow.summarize([ROW], IMAGE, fn, go_import=prefix, resolve_js=True)
            self.assertEqual(result["verified_replays"], verified)
            self.assertEqual(result["failed_replays"], 1 - verified)
            self.assertNotIn(prefix, json.dumps(result))
        for invalid in ("--trust", "a/../b", "a -b", "/tmp", "x.", "x" * 241):
            with self.assertRaises(ValueError):
                shadow.summarize([ROW], IMAGE, report, go_import=invalid)

    def test_two_runtimes(self):
        other = "sha256:" + "d" * 64
        def check(argv, data=None, timeout=120):
            self.assertEqual(argv[-2:], ["--head-sandbox", other])
            return report(argv, data)
        self.assertEqual(shadow.summarize([ROW], IMAGE, check, other)["verified_replays"], 1)
        with self.assertRaises(ValueError):
            shadow.summarize([ROW], IMAGE, report, "latest")

    def test_image_mismatch(self):
        def tamper(argv, data=None, timeout=120):
            code, result = report(argv, data)
            if data:
                result["head_image"] = IMAGE
            return code, result
        result = shadow.summarize([ROW], IMAGE, tamper, "sha256:" + "d" * 64)
        self.assertEqual(result["failed_replays"], 1)
        self.assertEqual(result["verified_replays"], 0)
        self.assertEqual(result["control_noise_or_unresolved"], 1)

        def missing(argv):
            _, result = report(argv)
            del result["base_image"]
            return 0, dict(result, changes=[], status="unchanged")
        result = shadow.summarize([ROW], IMAGE, missing)
        self.assertEqual(result["failure"], 1)
        self.assertEqual(result["unresolved_controls"], 1)

    def test_private_skips(self):
        def skipped(argv):
            _, result = report(argv)
            reasons = ("base_module_unavailable", "head_module_unavailable",
                       "unsupported_generated", "private-project", "unstable_or_unconfirmed")
            return 2, dict(result, changes=[], status="partial",
                           skipped=[dict(reason=r, path="private.py") for r in reasons])
        result = shadow.summarize([dict(ROW, control=False)], IMAGE, skipped)
        self.assertEqual(result["prs_with_skips"], dict(dependency=1, unsupported=1, other=1,
                                                        unstable_or_unconfirmed=1))
        self.assertNotIn("private", json.dumps(result))
        self.assertIsNone(result["control_noise_or_unresolved"])

    def test_controls_and_latency(self):
        statuses = iter(["partial", "unchanged", "inconclusive", "failure", "timeout"])

        def execute(argv):
            status = next(statuses)
            if status == "timeout":
                raise subprocess.TimeoutExpired("hidden", 120)
            if status == "failure":
                raise ValueError("private")
            _, initial = report(argv)
            return (0 if status == "unchanged" else 2), dict(initial, status=status, changes=[])
        with patch("shadow.time.monotonic", side_effect=[t for i in range(1, 6) for t in (0, i, i)]):
            result = shadow.summarize([ROW] * 5, IMAGE, execute)
        self.assertEqual(result["p50_ms"], 3000)
        self.assertEqual(result["p95_ms"], 5000)
        self.assertEqual(result["charged_p50_ms"], 120000)
        self.assertEqual(result["charged_p95_ms"], 120000)
        self.assertEqual(result["control_noise_or_unresolved"], 0.8)
        self.assertEqual(result["unresolved_controls"], 4)
        self.assertEqual(result["failure"], 1)
        self.assertEqual(result["timeout"], 1)
        self.assertEqual(result["inconclusive"], 1)
        self.assertEqual(result["noisy_controls"], 0)

    def test_pins(self):
        with self.assertRaises(ValueError):
            shadow.summarize([ROW], "runtime:latest", report)
        with tempfile.TemporaryDirectory() as temp:
            index = Path(temp) / "cases"
            for rows in ([ROW, ROW], [dict(ROW, head="HEAD")], [dict(ROW, control="true")], [dict(ROW, extra="x")]):
                index.write_text("\n".join(map(json.dumps, rows)))
                with self.assertRaises(ValueError):
                    shadow.cohort(index)
