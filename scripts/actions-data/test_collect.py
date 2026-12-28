"""Synthetic workflow metadata. No network or GitHub credentials required."""

from contextlib import redirect_stdout
import io
import json
from pathlib import Path
import subprocess
import tempfile
import unittest
from unittest.mock import Mock, patch

import collect


MONTH = "2024-02"
REPO = collect.REPOS[0]


def run(number, result, attempt=1, **extra):
    return dict(id=number, repo=REPO, private=False, event="pull_request",
                created_at="2024-02-29T23:59:59Z", status="completed",
                conclusion=result, run_attempt=attempt) | extra


def page(runs, total=None):
    return {"total_count": len(runs) if total is None else total, "workflow_runs": runs}


class SnapshotTests(unittest.TestCase):
    def test_committed_months(self):
        paths = sorted(collect.SNAPSHOTS.glob("*.json"))
        self.assertTrue(paths, "missing published snapshots")
        self.assertEqual(len(collect.REPOS), len(set(collect.REPOS)))
        for path in paths:
            with self.subTest(path=path.name):
                collect.validate_snapshot(json.loads(path.read_text(encoding="utf-8")), path.stem)

    def test_invalid_snapshots(self):
        counts = dict(sampled=11, runs=10, initialFailures=6, retriedFailures=4,
                      recovered=3, finalFailures=4, reruns=5)
        rows = [dict(repo=repo, **counts) for repo in collect.REPOS]
        snapshot = dict(month=MONTH, version=1, limitPerRepo=200,
                        collectedAt="2024-03-01T00:00:00Z", repositories=rows)
        collect.validate_snapshot(snapshot, MONTH)
        for change in (
            {"extra": "data"}, {"version": True}, {"version": 2}, {"month": "2023-12"},
            {"limitPerRepo": 201}, {"repositories": rows[:-1]}, {"repositories": rows[::-1]},
            {"collectedAt": "2024-02-01T00:00:00Z"}, {"collectedAt": None},
            {"collectedAt": "2024-03-01T01:00:00+01:00"}, {"collectedAt": "9999-01-01T00:00:00Z"},
        ):
            with self.subTest(fields=change.keys()), self.assertRaises(ValueError):
                collect.validate_snapshot(snapshot | change, MONTH)
        for change in (
            {"actor": "drop"}, {"repo": "other/project"}, {"runs": 2.0},
            {"sampled": 201}, {"runs": 12}, {"initialFailures": 11},
            {"retriedFailures": 7}, {"recovered": 5}, {"reruns": 3},
            {"reruns": 10}, {"finalFailures": 5}, {"finalFailures": 2}, {"runs": -1},
        ):
            invalid = [rows[0] | change, *rows[1:]]
            with self.subTest(change=change), self.assertRaises(ValueError):
                collect.validate_snapshot(snapshot | {"repositories": invalid}, MONTH)


class CollectorTests(unittest.TestCase):
    def test_eligible_and_retried(self):
        api = Mock(side_effect=[
            page([run(1, "failure"), run(2, "success"), run(3, "success", 3),
                  run(4, "failure", 2), run(5, "failure", 2), run(6, "cancelled", 2),
                  run(7, "success", 2), run(8, "timed_out"), run(9, "skipped")]),
            run(3, "failure"), run(4, "failure"), run(5, "success"), run(7, "cancelled"),
        ])
        self.assertEqual(collect.sample(api, REPO, MONTH), {
            "repo": REPO, "sampled": 9, "runs": 5, "initialFailures": 3,
            "retriedFailures": 2, "recovered": 1, "finalFailures": 3, "reruns": 3,
        })
        paths = [call.args[0] for call in api.call_args_list]
        self.assertIn("event=pull_request&status=completed&created=2024-02-01..2024-02-29", paths[0])
        self.assertEqual(paths[1:], [
            f"repos/{REPO}/actions/runs/{number}/attempts/1?exclude_pull_requests=true"
            for number in (3, 4, 5, 7)
        ])

    def test_page_cap_before_exclusions(self):
        rows = [run(i + 1, "success" if i % 2 else "cancelled") for i in range(200)]
        api = Mock(side_effect=[page(rows[:100], 900), page(rows[100:], 900)])
        sample = collect.sample(api, REPO, MONTH)
        self.assertEqual((sample["runs"], sample["sampled"]), (100, 200))
        self.assertEqual(api.call_count, 2)
        self.assertTrue(api.call_args.args[0].endswith("per_page=100&page=2"))

    def test_skip_empty_and_allow_short_last_page(self):
        self.assertEqual(collect.sample(Mock(return_value=page([])), REPO, MONTH)["sampled"], 0)
        api = Mock(side_effect=[page([run(i, "failure") for i in range(1, 101)], 101),
                                page([run(101, "failure")], 101)])
        self.assertEqual(collect.sample(api, REPO, MONTH)["runs"], 101)

    def test_reject_incomplete_or_invalid_metadata(self):
        first = run(1, "failure")
        retry = run(1, "success", 2)
        full = page([run(i, "success") for i in range(1, 101)], 101)
        for responses in (
            [page([first], 3)],
            [page([first, first])],
            [full, page([first], 101)],
            [full, page([run(101, "failure")], 102)],
            [page([run(2, "failure", created_at="2024-02-01T00:00:00Z"), first])],
            [page([retry]), run(2, "failure")],
            [page([retry]), retry],
            *([page([first | change])] for change in (
                {"repo": "other/repo"}, {"private": True}, {"event": "push"},
                {"status": "queued"}, {"created_at": "2024-03-01T00:00:00Z"},
                {"conclusion": None}, {"run_attempt": 0}, {"id": "1"},
            )),
        ):
            with self.subTest(responses=responses), self.assertRaises(ValueError):
                collect.sample(Mock(side_effect=responses), REPO, MONTH)

    def test_validate_month_before_api_calls(self):
        api = Mock()
        for month in ("2024-00", "2024-13", "2024-2", "2024-02/..", "9999-01"):
            with self.assertRaises(ValueError):
                collect.collect(month, api)
        api.assert_not_called()

    @patch.object(collect, "REPOS", (REPO,))
    def test_only_counts_published_and_existing_file_survives_errors(self):
        with tempfile.TemporaryDirectory() as tmp, redirect_stdout(io.StringIO()):
            target = Path(tmp) / f"{MONTH}.json"
            api = Mock(side_effect=[page([run(1, "success", actor="drop", title="drop")]),
                                    page([]), RuntimeError("unavailable")])
            collect.collect(MONTH, api, Path(tmp))
            snapshot = target.read_text()
            data = json.loads(snapshot)
            self.assertEqual(data["repositories"], [{
                "repo": REPO, "sampled": 1, "runs": 1, "initialFailures": 0,
                "retriedFailures": 0, "recovered": 0, "finalFailures": 0, "reruns": 0,
            }])
            self.assertNotIn("drop", snapshot)
            for failure in (ValueError, RuntimeError):
                with self.assertRaises(failure):
                    collect.collect(MONTH, api, Path(tmp))
                self.assertEqual(target.read_text(), snapshot)

    @patch.object(subprocess, "run")
    def test_budget_and_redacted_failure(self, gh):
        gh.return_value = subprocess.CompletedProcess([], 1, b"private body", b"private message")
        api = collect.GitHub()
        api.remaining = 1
        with self.assertRaisesRegex(RuntimeError, "^GitHub API failed") as error:
            api("path", "fields")
        self.assertNotIn("private", str(error.exception))
        with self.assertRaisesRegex(RuntimeError, "budget"):
            api("path", "fields")
        self.assertEqual(gh.call_count, 1)

    @patch("time.sleep")
    @patch.object(subprocess, "run")
    def test_transient_retries_are_bounded(self, gh, sleep):
        gh.side_effect = [
            subprocess.TimeoutExpired([], 45),
            subprocess.CompletedProcess([], 1, b"", b"HTTP 502"),
            subprocess.CompletedProcess([], 0, b'{"total_count": 12}', b""),
        ]
        self.assertEqual(collect.GitHub()("path", "fields"), {"total_count": 12})
        self.assertEqual(gh.call_count, 3)
        self.assertEqual(sleep.call_count, 2)
        gh.side_effect = subprocess.TimeoutExpired([], 45)
        with self.assertRaisesRegex(RuntimeError, "three attempts"):
            collect.GitHub()("path", "fields")
        self.assertEqual(gh.call_count, 6)


if __name__ == "__main__":
    unittest.main()
