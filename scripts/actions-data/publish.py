"""Open or merge a verified monthly Actions snapshot from a trusted local install."""

import argparse
import base64
from datetime import datetime, timedelta, timezone
import json
import os
import re
import subprocess

from collect import month_range, validate_snapshot

REPO = "liorheber/ci-kit"
DIRECTORY = "site/src/research/snapshots"
BOT = "github-actions[bot]"
REQUIRED = {("CI", "verify"), ("PR checks", "ci-kit")}


def gh(*args):
    # Use the Mac's saved gh login. Don't inherit token, repository or host overrides.
    result = subprocess.run(
        ["gh", *args], capture_output=True, stdin=subprocess.DEVNULL, timeout=45,
        env={"HOME": os.environ["HOME"], "PATH": os.environ["PATH"], "GH_PROMPT_DISABLED": "1"},
    )
    if result.returncode:
        raise RuntimeError("GitHub request failed. Check gh access and repository rules.")
    return json.loads(result.stdout)


def api(path, method="GET", **fields):
    args = [arg for key, value in fields.items() for arg in ("-f", f"{key}={value}")]
    return gh("api", "--hostname", "github.com", "-X", method, f"repos/{REPO}/{path}", *args)


def prepared(parent, sha):
    # The bot's git identity alone is forgeable. Match the post-push step on main.
    runs = api("actions/workflows/actions-data.yml/runs"
               f"?branch=main&head_sha={parent}&status=success")["workflow_runs"]
    for run in runs:
        if not (run["head_sha"] == parent and run["head_branch"] == "main"
                and run["head_repository"]["full_name"] == REPO
                and run["event"] in ("schedule", "workflow_dispatch")
                and run["conclusion"] == "success"):
            continue
        for job in api(f"actions/runs/{int(run['id'])}/jobs")["jobs"]:
            if job["name"] == "prepare" and job["conclusion"] == "success":
                if any(step["name"] == f"Prepared {sha}" and step["conclusion"] == "success"
                       for step in job["steps"]):
                    return True
    return False


def verify_branch(month, sha):
    path = f"{DIRECTORY}/{month}.json"
    diff = api(f"compare/main...{sha}")
    parent = diff["merge_base_commit"]["sha"]
    if not (diff["ahead_by"] == 1 and len(diff["commits"]) == len(diff["files"]) == 1
            and diff["files"][0]["filename"] == path and diff["files"][0]["status"] == "added"):
        raise ValueError("expected one commit adding only the monthly file")
    commit = diff["commits"][0]
    if not (commit["sha"] == sha and [p["sha"] for p in commit["parents"]] == [parent]
            and commit["author"]["login"] == commit["committer"]["login"] == BOT
            and prepared(parent, sha)):
        raise ValueError("missing trusted monthly workflow provenance")

    tree = api(f"git/trees/{commit['commit']['tree']['sha']}?recursive=1")
    entry, = [item for item in tree["tree"] if item["path"] == path]
    if not (tree["truncated"] is False and entry["mode"] == "100644"
            and entry["type"] == "blob" and entry["size"] <= 65536
            and entry["sha"] == diff["files"][0]["sha"]):
        raise ValueError("expected a small, regular snapshot file")
    blob = api(f"git/blobs/{entry['sha']}")
    if blob["sha"] != entry["sha"] or blob["encoding"] != "base64":
        raise ValueError("unexpected snapshot blob")
    raw = base64.b64decode(blob["content"])
    data = json.loads(raw)
    validate_snapshot(data, month)
    # Also reject duplicate keys and bytes outside the collector's output format.
    if raw != (json.dumps(data, indent=2) + "\n").encode():
        raise ValueError("unexpected snapshot encoding")
    return diff["base_commit"]["sha"]


def ready(number, branch, sha, base):
    pr = gh("pr", "view", str(number), "-R", REPO, "--json",
            "headRefOid,baseRefOid,headRefName,baseRefName,isCrossRepository,"
            "state,isDraft,changedFiles,mergeStateStatus,reviewDecision,statusCheckRollup")
    if not (pr["state"] == "OPEN" and pr["isDraft"] is False and pr["isCrossRepository"] is False
            and pr["baseRefName"] == "main" and pr["baseRefOid"] == base
            and pr["headRefName"] == branch and pr["headRefOid"] == sha and pr["changedFiles"] == 1):
        raise ValueError("unexpected PR or changed revisions")

    # Fetch the head and its check runs and commit statuses in the same query.
    checks = pr["statusCheckRollup"]
    if not checks or len(checks) >= 100:  # Never rely on a possibly truncated page.
        return False
    passed = set()
    for check in checks:
        if check["__typename"] == "CheckRun":
            if check["status"] != "COMPLETED" or check["conclusion"] != "SUCCESS":
                return False
            passed.add((check["workflowName"], check["name"]))
        elif check["__typename"] != "StatusContext" or check["state"] != "SUCCESS":
            return False
    return (REQUIRED <= passed and pr["mergeStateStatus"] == "CLEAN"
            and pr["reviewDecision"] in ("", None, "APPROVED"))


def publish(month):
    month_range(month)
    branch = f"data/actions-{month}"
    refs = api(f"git/matching-refs/heads/{branch}")
    heads = [ref["object"]["sha"] for ref in refs if ref["ref"] == f"refs/heads/{branch}"]
    if not heads:
        return "No monthly branch."
    sha, = heads
    if not re.fullmatch("[0-9a-f]{40}", sha):
        raise ValueError("invalid branch head")
    pulls = api(f"pulls?head=liorheber:{branch}&state=all")
    if not isinstance(pulls, list):
        raise ValueError("unexpected PR listing")
    if any(pr["state"] == "closed" for pr in pulls):
        return "Monthly PR already closed."
    if any(item["name"] == f"{month}.json" for item in api(f"contents/{DIRECTORY}?ref=main")):
        return "Snapshot already on main."

    base = verify_branch(month, sha)
    title = f"Add public workflow statistics for {month}"
    if not pulls:
        # Recheck immediately before creation. GitHub creates PRs by branch name.
        if api(f"git/ref/heads/{branch}")["object"]["sha"] != sha:
            raise ValueError("monthly branch moved")
        pr = api("pulls", "POST", head=branch, base="main", title=title,
                 body=f"Adds the {month} aggregate snapshot prepared by Monthly Actions data.")
    else:
        pr, = pulls
    number = int(pr["number"])
    if not (pr["head"]["repo"]["full_name"] == REPO and pr["head"]["ref"] == branch
            and pr["head"]["sha"] == sha and pr["base"]["ref"] == "main"):
        raise ValueError("unexpected PR head or base")
    if not pulls:
        return f"Opened PR #{number}. Waiting for checks."
    if not ready(number, branch, sha, base):
        return f"PR #{number} waiting for all checks and merge requirements."
    result = api(f"pulls/{number}/merge", "PUT", sha=sha, merge_method="squash",
                 commit_title=title, commit_message="")
    if result["merged"] is not True:
        raise RuntimeError("GitHub did not merge the PR")
    return f"Merged PR #{number}."


def scheduled_month(today):
    if today.day >= 15:
        return (today.replace(day=1) - timedelta(days=1)).strftime("%Y-%m")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("month", nargs="?", metavar="YYYY-MM",
                        default=scheduled_month(datetime.now(timezone.utc).date()))
    args = parser.parse_args()
    if args.month:
        try:
            print(args.month, publish(args.month))
        except (ValueError, RuntimeError) as exc:
            parser.exit(1, f"Publication stopped: {exc}\n")
        except (OSError, subprocess.TimeoutExpired, TypeError, AttributeError, KeyError):
            parser.exit(1, "Publication stopped. Check gh and GitHub response metadata.\n")
