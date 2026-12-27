"""Invented reports only. Never run Docker, ci-kit or an enrolled project."""
import base64
import io
import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest
from unittest.mock import patch

import shadow

IMAGE = "sha256:" + "c" * 64
ROW = {"base": "a" * 40, "head": "b" * 40, "control": True}


def report(argv, data=None, timeout=120, *, compared=1, changed=True):
    call = dict(path="demo.py", function="fee", args=["private"])
    raw = json.dumps(call).encode()
    token = base64.urlsafe_b64encode(raw).rstrip(b"=").decode()
    change = dict(path=call["path"], function=call["function"],
                  input=dict(args=call["args"], source="recorded" if data else "generated"),
                  before=dict(kind="return", value=1), after=dict(kind="return", value=2),
                  replay="ci-kit " + " ".join(argv) + " --replay " + token)
    return 1, dict(command="prove", base_image=argv[2], head_image=argv[-1] if "--head-sandbox" in argv else argv[2],
                   base=argv[4], head=argv[6], status="changed", compared=compared,
                   changes=[change] if changed else [], targets=1, exercised=int(compared > 0),
                   coverage=[dict(path=call["path"], function=call["function"], inputs=compared,
                                  compared=compared, changes=int(changed))])


class TestShadow(unittest.TestCase):
    def test_direct_and_indirect_coverage_stay_separate(self):
        source = "store.go"

        def run(argv):
            _, r = report(argv, changed=False)
            first = dict(r["coverage"][0], path=source)
            second = dict(path="private.go", function="store.amount", inputs=1, compared=0, changes=0,
                          entered_via=dict(path=source, function=caller))
            return code, dict(r, status=status, targets=2, exercised=total, coverage=[first, second],
                              exploration=dict(attempts=0, compared=0, changes=0))

        caller, total, status, code = "fee", 1, "partial", 2
        result = shadow.summarize([ROW], IMAGE, run, explore=True)
        self.assertEqual([result[k] for k in ("targets", "exercised", "entered_via")], [2, 1, 1])
        self.assertEqual(result["unresolved_controls"], 1)
        self.assertNotIn("private", json.dumps(result))
        for source, caller, total, status, code in [
            ("store.go", "missing", 1, "partial", 2),
            ("store.go", "fee", 2, "partial", 2),
            ("store.go", "fee", 1, "unchanged", 0),
            ("other/store.go", "fee", 1, "partial", 2),
            ("store.py", "fee", 1, "partial", 2),
        ]:
            result = shadow.summarize([ROW], IMAGE, run, explore=True)
            self.assertEqual(result["failure"], 1)
            self.assertEqual(result["targets"], 0)
            self.assertEqual(result["unresolved_controls"], 1)

    def test_inconsistent_replay_coverage(self):
        def run(argv, data=None, timeout=120):
            code, r = report(argv, data)
            if data:
                r["coverage"][0]["changes"] = 0
            return code, r
        result = shadow.summarize([ROW], IMAGE, run)
        self.assertEqual((result["failed_replays"], result["noisy_controls"]), (1, 1))
        self.assertEqual(result["targets"], 1)

    def test_channel_diagnostics(self):
        self.assertEqual(shadow.skip_categories({"skipped":[{"reason":"go_stream_timeout_generated"},
                        {"reason":"go_stream_pending_chosen"}]}), {"budget","unsupported"})

    def test_explore_cli_pins_layout_and_replays_only_the_verified_call(self):
        head = "sha256:" + "d" * 64
        prefix = ["prove", "--sandbox", IMAGE, "--base", ROW["base"], "--head", ROW["head"],
                  "--head-sandbox", head]
        layout = ["--go-import", "example.org/private", "--resolve-js"]
        seen = []

        def execute(argv, data=None, timeout=120):
            seen.append(argv)
            code, result = report(prefix, data)
            result["changes"][0]["replay"] += " " + " ".join(layout)
            if data is None:
                result["exploration"] = shadow.decode('{"attempts":5,"compared":2,"changes":1}')
                result["sources"] = shadow.decode('{"generated":4}')
                result["compared"] = 4
                result["coverage"][0].update(inputs=4, compared=4)
            else:
                self.assertEqual(json.loads(data), dict(path="demo.py", function="fee", args=["private"]))
            return code, result

        with tempfile.TemporaryDirectory() as tmp:
            index = Path(tmp) / "index"
            index.write_text(json.dumps(ROW))
            args = ["shadow.py", str(index), "--ci-kit", sys.executable, "--repo", tmp, "--sandbox", IMAGE,
                    "--head-sandbox", head, *layout, "--explore"]
            with patch("sys.argv", args), patch("shadow.clean_checkout"), patch("shadow.runner", return_value=execute), \
                    patch("sys.stdout", new_callable=io.StringIO) as output:
                shadow.main()
                result = json.loads(output.getvalue())
        self.assertEqual(seen, [prefix + layout + ["--explore"], prefix + layout])
        self.assertEqual(result["policy"], "explore")
        self.assertEqual(result["prs_with_exploration"], 1)
        self.assertEqual(result["exploration_attempts"], 5)
        self.assertEqual(result["exploration_compared"], 2)
        self.assertEqual(result["exploration_changes"], 1)
        self.assertEqual(result["compared"], 4)
        self.assertEqual(result["changes"], 1)
        self.assertEqual(result["verified_replays"], 1)
        self.assertNotIn("private", json.dumps(result))

    def test_disjoint_policies_including_abstentions(self):
        def execute(argv, data=None, timeout=120, *, proposals=None):
            initial = data is None
            self.assertEqual("--explore" in argv, initial and explore)
            self.assertEqual(proposals, (archive or None) if initial else None)
            code, result = report([flag for flag in argv if flag != "--explore"], data)
            if initial:
                result["sources"] = {"generated": 1}
                if proposals:
                    result.update(proposals_loaded=1, sources={"proposed": 1})
                    result["changes"][0]["input"]["source"] = "proposed"
                if explore:
                    result["exploration"] = dict(attempts=0, compared=0, changes=0)
            return code, result

        for explore, archive, policy in [(False, None, "default"), (False, b"", "proposals"),
                                         (True, None, "explore"), (True, b"", "proposals+explore"),
                                         (True, b"private", "proposals+explore")]:
            read = None if archive is None else lambda _: archive
            result = shadow.summarize([ROW], IMAGE, execute, read_proposals=read, explore=explore)
            self.assertEqual(result["policy"], policy)
            self.assertEqual(result["verified_replays"], 1)
            self.assertEqual(result["verified_proposed_replays"], int(bool(archive)))
            self.assertEqual(result["prs_with_exploration"], 0)
            self.assertEqual(result["exploration_changes"], 0)

    def test_explore_report_validation(self):
        def execute(argv, data=None, timeout=120):
            _, result = report(argv, changed=False)
            result.update(status="unchanged", changes=[], sources={"generated": 1})
            if stats is not None:
                result["exploration"] = stats
            return 0, result

        valid = dict(attempts=2, compared=1, changes=0)
        for stats in (None, {}, dict(valid, attempts=129), dict(valid, attempts=True),
                      dict(valid, compared="1"), dict(valid, changes=-1), dict(valid, changes=1),
                      dict(valid, compared=2), dict(valid, attempts=0)):
            result = shadow.summarize([ROW], IMAGE, execute, explore=True)
            self.assertEqual(result["failure"], 1, stats)
            self.assertEqual(result["unresolved_controls"], 1)
            self.assertEqual(result["exploration_attempts"], 0)
            self.assertEqual(result["compared"], 0)
        stats = valid
        self.assertEqual(shadow.summarize([ROW], IMAGE, execute)["failure"], 1)

        def early(argv):
            _, result = report(argv)
            return 0, dict(result, status="no_targets", changes=[], compared=0, coverage=[], targets=0, exercised=0)
        result = shadow.summarize([ROW], IMAGE, early, explore=True)
        self.assertEqual(result["no_targets"], 1)
        self.assertEqual(result["exploration_attempts"], 0)
        self.assertEqual(result["policy"], "explore")

    def test_exploration_totals_with_proposals_and_abstentions(self):
        second = dict(ROW, head="e" * 40)

        def execute(argv, *, proposals=None):
            self.assertIn("--explore", argv)
            _, result = report(argv, compared=4, changed=False)
            result.update(status="unchanged")
            if proposals:
                result.update(proposals_loaded=1, sources={"proposed": 1, "generated": 3},
                              exploration=dict(attempts=5, compared=3, changes=0))
            else:
                result.update(sources={"generated": 4}, exploration=dict(attempts=3, compared=1, changes=0))
            return 0, result

        result = shadow.summarize([ROW, second], IMAGE, execute, explore=True,
                                  read_proposals=lambda row: b"private" if row == ROW else b"")
        self.assertEqual(result["unchanged"], 2)
        self.assertEqual(result["compared"], 8)
        self.assertEqual(result["proposed_compared"], 1)
        self.assertEqual(result["prs_with_exploration"], 2)
        self.assertEqual(result["exploration_attempts"], 8)
        self.assertEqual(result["exploration_compared"], 4)

    def test_reject_exploration_during_replay(self):
        def execute(argv, data=None, timeout=120):
            code, result = report(argv, data)
            if data:
                result["exploration"] = dict(attempts=0, compared=0, changes=0)
            return code, result
        result = shadow.summarize([ROW], IMAGE, execute)
        self.assertEqual(result["verified_replays"], 0)
        self.assertEqual(result["failed_replays"], 1)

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
        with patch("shadow.time.monotonic", side_effect=[1, 4, 5, 6, 9]):
            result = shadow.summarize([row], IMAGE, report, read_proposals=lambda _: b"")
        self.assertEqual(result["through_replay_p50_ms"], 125000)
        self.assertEqual(result["through_replay_at_least_120s"], 1)
        self.assertEqual(result["prs_with_unverified_changes"], 0)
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
                _, result = report(argv, changed=False)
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
                r["coverage"][0].update(inputs=2, compared=2, changes=2)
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
            _, result = report(argv, changed=False)
            reasons = ("base_module_unavailable", "head_module_unavailable",
                       "unsupported_generated", "private-project", "unstable_or_unconfirmed")
            return 2, dict(result, changes=[], status="partial",
                           skipped=[dict(reason=r, path="private.py") for r in reasons])
        result = shadow.summarize([dict(ROW, control=False)], IMAGE, skipped)
        self.assertEqual(result["prs_with_skips"], dict(dependency=1, unsupported=1, other=1,
                                                        unstable_or_unconfirmed=1))
        self.assertNotIn("private", json.dumps(result))
        self.assertIsNone(result["control_noise_or_unresolved"])

    def test_failed_replay_cannot_lower_pilot_time(self):
        def fail(argv, data=None, timeout=120):
            if data is not None:
                raise ValueError("missing result")
            return report(argv)
        for end, expected in [(6, 120000), (135, 135000)]:
            with patch("shadow.time.monotonic", side_effect=[0, 1, 2, 3, end]):
                result = shadow.summarize([ROW], IMAGE, fail)
            self.assertEqual(result["charged_p50_ms"], 1000)
            self.assertEqual(result["through_replay_p50_ms"], expected)
            self.assertEqual(result["through_replay_p95_ms"], expected)
            self.assertEqual(result["prs_with_unverified_changes"], 1)
            self.assertEqual(result["through_replay_at_least_120s"], 1)

    def test_controls_and_latency(self):
        statuses = iter(["partial", "unchanged", "inconclusive", "failure", "timeout"])

        def execute(argv):
            status = next(statuses)
            if status == "timeout":
                raise subprocess.TimeoutExpired("hidden", 120)
            if status == "failure":
                raise ValueError("private")
            _, initial = report(argv, changed=False, compared=int(status!="inconclusive"))
            return (0 if status == "unchanged" else 2), dict(initial, status=status, changes=[])
        with patch("shadow.time.monotonic", side_effect=[t for i in range(1, 6) for t in (0, i, i, i)]):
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
