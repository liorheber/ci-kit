"""Offline checks for the synthetic trial and its witness predicates."""

import io
import json
import os
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile
import unittest
from unittest.mock import patch

import run


CREDIT = {"args": [1], "prior_args": [[5], [5]]}
DAY_PASS = {"typed": True, "args": [{"day": {"$date": "2028-02-29"}, "tag": {"$bytes": "4142"}}]}


class TrialTests(unittest.TestCase):
    def test_invalid_options_stop_before_any_run(self):
        for flags in ("--agent fx", "--ai-rounds 2", "--live --ai-rounds 4",
                      "--live --agent fx --ai-rounds 7", "--live --agent fx --ai-rounds 0"):
            with self.subTest(flags=flags), patch.object(sys, "argv", ["run.py", *flags.split()]), \
                    patch.object(sys, "stderr", io.StringIO()), patch.object(run, "run") as trial:
                with self.assertRaises(SystemExit):
                    run.main()
                trial.assert_not_called()

    @patch.object(run, "runtime_path", return_value="/tools")
    @patch.dict(os.environ, {"HOME": "/home", "AI_GATEWAY_API_KEY": "test"}, clear=True)
    @patch.object(subprocess, "run")
    def test_only_live_arm_receives_model_options(self, execute, _path):
        execute.return_value = subprocess.CompletedProcess([], 0, b'{"base":"a","head":"b"}')
        params = "ci-kit", ".", "a", "b"
        run.prove(*params, agent="fx", rounds=3)
        run.prove(*params, live="claude-cli", agent="fx", rounds=3)
        run.prove(*params, token="replay")
        baseline, live, replay = execute.call_args_list
        for call in (baseline, replay):
            self.assertEqual(call.kwargs["env"], {"PATH": "/tools"})
            self.assertNotIn("--ai", call.args[0])
            self.assertNotIn("--agent", call.args[0])
        self.assertEqual(replay.args[0][-2:], ["--replay", "replay"])
        self.assertEqual(live.args[0][-7:], ["--ai", "--llm", "claude-cli", "--ai-rounds", "3",
                                             "--agent", "fx"])
        self.assertEqual(live.kwargs["env"], {"PATH": "/tools", "HOME": "/home"})

    def test_structured_witness_requires_all_steps_and_types(self):
        self.assertTrue(run.credit_witness(CREDIT))
        self.assertFalse(run.credit_witness({"args": [11]}))
        self.assertFalse(run.credit_witness(dict(CREDIT, prior_args=[[5], [4]])))
        self.assertFalse(run.credit_witness(dict(CREDIT, args=[True])))
        self.assertTrue(run.pass_witness(DAY_PASS))
        self.assertFalse(run.pass_witness(dict(DAY_PASS, typed=False)))
        self.assertFalse(run.pass_witness(dict(DAY_PASS, args=[{"tag": {"$bytes": "4142"}}])))

    def test_wrong_agent_and_valid_but_different_replay_do_not_count(self):
        change = {"path": "example.mjs", "function": "check", "input": dict(CREDIT, source="ai"),
                  "before": {"kind": "return", "value": True},
                  "after": {"kind": "return", "value": False}, "replay": "ci-kit prove --replay abc"}
        report = {"status": "changed", "changes": [change], "sources": {"ai": 1},
                  "ai": {"status": "complete", "agent": "fx"}}

        def replay(_token):
            other = dict(CREDIT, source="replay", args=[2], prior_args=[[4], [5]])
            return {"status": "changed", "changes": [dict(change, input=other)]}

        pair = run.EXTENDED[0]
        self.assertEqual(run.classify(report, pair, "bug", True, replay), "inconclusive")
        self.assertEqual(run.classify(report, pair, "bug", True, replay, "fx"), "replay_failed")

    @unittest.skipUnless(shutil.which("ci-kit") and shutil.which("node"), "needs ci-kit and Node")
    def test_extended_fixtures_and_replay(self):
        # These are test vectors only. The discovery trial never receives them.
        for pair, call in zip(run.EXTENDED, [CREDIT, DAY_PASS]):
            for kind, expected in [("bug", "reproduced"), ("control", "clean")]:
                with self.subTest(pair=pair.name, kind=kind), tempfile.TemporaryDirectory() as path:
                    repo = Path(path)
                    case = run.Case(pair.name, pair.extension, pair.source, pair.old, getattr(pair, kind))
                    base, head = run.fixture(repo, case)
                    data = dict(call, function="check", path="example." + pair.extension)
                    (repo / "calls.jsonl").write_text(json.dumps(data) + "\n", encoding="utf-8")
                    result = subprocess.run(
                        ["ci-kit", "prove", "--trust", "--json", "--base", base, "--head", head,
                         "--chosen", "calls.jsonl", "--recorded-only"],
                        env={"PATH": run.runtime_path()}, cwd=repo, capture_output=True, timeout=30)
                    report = json.loads(result.stdout)
                    score = run.classify(report, pair, kind, False,
                                         lambda token: run.prove("ci-kit", repo, base, head, token=token))
                    self.assertEqual(score, expected)


if __name__ == "__main__":
    unittest.main()
