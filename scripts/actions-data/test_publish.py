"""Offline publication scenarios. All gh invocations are intercepted."""

import base64
from datetime import date
import json
import subprocess
import unittest
from unittest.mock import patch

import collect
import publish

MONTH = "2024-02"
BRANCH = f"data/actions-{MONTH}"
PATH = f"{publish.DIRECTORY}/{MONTH}.json"
SHA, PARENT, BASE, BLOB, TREE = (c * 40 for c in "abcde")


class PublicationTests(unittest.TestCase):
    def setUp(self):
        mock = patch("subprocess.run", side_effect=self.github)
        self.addCleanup(mock.stop)
        self.run_gh = mock.start()
        self.writes = []
        self.snapshot = dict(
            version=1, month=MONTH, collectedAt="2024-03-15T06:20:00Z", limitPerRepo=200,
            repositories=[dict(repo=repo, sampled=2, runs=2, initialFailures=0,
                               finalFailures=0, reruns=0, retriedFailures=0, recovered=0)
                          for repo in collect.REPOS])
        self.ref = dict(ref=f"refs/heads/{BRANCH}", object=dict(sha=SHA))
        self.commit = dict(sha=SHA, parents=[dict(sha=PARENT)], commit=dict(tree=dict(sha=TREE)),
                           author=dict(login=publish.BOT), committer=dict(login=publish.BOT))
        self.diff = dict(base_commit=dict(sha=BASE), merge_base_commit=dict(sha=PARENT),
                         ahead_by=1, commits=[self.commit],
                         files=[dict(filename=PATH, status="added", sha=BLOB)])
        self.entry = dict(path=PATH, type="blob", mode="100644", size=5000, sha=BLOB)
        self.step = dict(name=f"Prepared {SHA}", conclusion="success")
        self.pr = dict(number=9, state="open", base=dict(ref="main"),
                       head=dict(ref=BRANCH, repo=dict(full_name=publish.REPO), sha=SHA))
        self.checks = [
            {"__typename": "CheckRun", "name": name, "workflowName": workflow,
             "status": "COMPLETED", "conclusion": "SUCCESS"}
            for workflow, name in [("CI", "verify"), ("PR checks", "ci-kit")]
        ] + [{"__typename": "StatusContext", "context": "Deployment", "state": "SUCCESS"}]
        self.view = dict(state="OPEN", isCrossRepository=False, isDraft=False,
                         baseRefName="main", headRefName=BRANCH, headRefOid=SHA, baseRefOid=BASE,
                         changedFiles=1, mergeStateStatus="CLEAN", reviewDecision="",
                         statusCheckRollup=self.checks)
        self.pulls = f"pulls?head=liorheber:{BRANCH}&state=all"
        self.refs = f"git/matching-refs/heads/{BRANCH}"
        self.main = f"contents/{publish.DIRECTORY}?ref=main"
        self.responses = {
            self.refs: [self.ref], self.pulls: [self.pr], self.main: [],
            f"git/ref/heads/{BRANCH}": self.ref, f"compare/main...{SHA}": self.diff,
            f"actions/workflows/actions-data.yml/runs?branch=main&head_sha={PARENT}&status=success":
                dict(workflow_runs=[dict(id=42, head_sha=PARENT, head_branch="main",
                                         head_repository=dict(full_name=publish.REPO),
                                         event="schedule", conclusion="success")]),
            "actions/runs/42/jobs": dict(jobs=[dict(name="prepare", conclusion="success",
                                                    steps=[self.step])]),
            f"git/trees/{TREE}?recursive=1": dict(tree=[self.entry], truncated=False),
            "pulls": self.pr, "pulls/9/merge": dict(merged=True),
        }

    def github(self, cmd, **kwargs):
        self.assertEqual(cmd[0], "gh")
        self.assertEqual(set(kwargs["env"]), {"HOME", "PATH", "GH_PROMPT_DISABLED"})
        if cmd[1] == "api":
            self.assertEqual(cmd[2:5], ["--hostname", "github.com", "-X"])
            method, endpoint = cmd[5:7]
            prefix = "repos/liorheber/ci-kit/"
            self.assertTrue(endpoint.startswith(prefix))
            path = endpoint[len(prefix):]
            if method != "GET":
                self.writes.append((method, path, dict(f.split("=", 1) for f in cmd[8::2])))
            if path == f"git/blobs/{BLOB}":
                raw = (json.dumps(self.snapshot, indent=2) + "\n").encode()
                reply = dict(sha=BLOB, encoding="base64", content=base64.b64encode(raw).decode())
            else:
                reply = self.responses[path]
        else:
            self.assertEqual(cmd[1:7], ["pr", "view", "9", "-R", "liorheber/ci-kit", "--json"])
            self.assertEqual(set(cmd[7].split(",")), set(self.view))
            reply = self.view
        return subprocess.CompletedProcess(cmd, 0, json.dumps(reply), "")

    def test_scheduled_month_and_explicit_period_guard(self):
        self.assertIsNone(publish.scheduled_month(date(2025, 3, 14)))
        self.assertEqual(publish.scheduled_month(date(2025, 1, 15)), "2024-12")
        self.assertEqual(publish.scheduled_month(date(2024, 3, 31)), MONTH)
        for bad in ("2024-2", "../main", "9999-01"):
            with self.assertRaises(ValueError):
                publish.publish(bad)
        self.run_gh.assert_not_called()

    def test_open_then_merge_only_the_checked_sha(self):
        self.responses[self.pulls] = []
        self.assertIn("Opened", publish.publish(MONTH))
        (method, path, fields), = self.writes
        self.assertEqual((method, path, fields["base"], fields["head"]),
                         ("POST", "pulls", "main", BRANCH))
        self.responses[self.pulls] = [self.pr]
        self.assertIn("Merged", publish.publish(MONTH))
        self.assertEqual(len(self.writes), 2)
        method, path, fields = self.writes[1]
        self.assertEqual((method, path, fields["sha"], fields["merge_method"]),
                         ("PUT", "pulls/9/merge", SHA, "squash"))

    def test_absent_closed_or_published(self):
        for path, value in ((self.refs, []), (self.pulls, [dict(state="closed")]),
                            (self.main, [dict(name=f"{MONTH}.json")])):
            with patch.dict(self.responses, {path: value}):
                publish.publish(MONTH)
        self.assertFalse(self.writes)

    def test_reject_untrusted_or_moved_branch_before_opening(self):
        self.responses[self.pulls] = []
        for obj, change in (
            (self.diff, dict(ahead_by=2)), (self.diff, dict(files=self.diff["files"] * 2)),
            (self.diff["files"][0], dict(status="modified")),
            (self.diff["files"][0], dict(filename=".github/workflows/ci.yml")),
            (self.commit, dict(parents=[dict(sha=BASE)])),
            (self.commit, dict(author=dict(login="other"))),
            (self.step, dict(name=f"Prepared {BASE}")), (self.step, dict(conclusion="skipped")),
            (self.entry, dict(mode="120000")), (self.entry, dict(mode="100755")),
            (self.snapshot, dict(extra="unsafe")), (self.snapshot, dict(month="2024-01")),
            (self.responses, {f"git/ref/heads/{BRANCH}": dict(object=dict(sha=BASE))}),
        ):
            with self.subTest(change=change), patch.dict(obj, change), self.assertRaises(ValueError):
                publish.publish(MONTH)
        self.assertFalse(self.writes)

    def test_unexpected_pr_or_new_head(self):
        for obj, change in (
            (self.pr["head"], dict(repo=dict(full_name="other/ci-kit"))),
            (self.pr["head"], dict(ref="other")), (self.pr["head"], dict(sha=BASE)),
            (self.view, dict(headRefOid=BASE)), (self.view, dict(baseRefName="other")),
            (self.view, dict(isDraft=True)), (self.view, dict(changedFiles=2)),
        ):
            with patch.dict(obj, change), self.assertRaises(ValueError):
                publish.publish(MONTH)
        self.assertFalse(self.writes)

    def test_no_merge_for_missing_failed_or_pending_checks(self):
        for obj, change in (
            (self.view, dict(statusCheckRollup=[])),
            (self.view, dict(statusCheckRollup=self.checks[1:])),
            (self.view, dict(mergeStateStatus="BLOCKED")),
            (self.view, dict(reviewDecision="CHANGES_REQUESTED")),
            (self.checks[0], dict(workflowName="other")),
            (self.checks[1], dict(status="IN_PROGRESS")),
            (self.checks[1], dict(conclusion="SKIPPED")),
            (self.checks[2], dict(state="FAILURE")),
        ):
            with patch.dict(obj, change):
                self.assertIn("waiting", publish.publish(MONTH))
        self.assertFalse(self.writes)

    def test_redact_gh_errors(self):
        self.run_gh.side_effect = None
        self.run_gh.return_value = subprocess.CompletedProcess([], 1, "private", "private")
        with self.assertRaises(RuntimeError) as error:
            publish.publish(MONTH)
        self.assertNotIn("private", str(error.exception))


if __name__ == "__main__":
    unittest.main()
