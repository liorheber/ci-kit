"""Invented reports only. Never run Docker, ci-kit or an enrolled project."""
import base64
import json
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
