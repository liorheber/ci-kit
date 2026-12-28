"""Collect monthly public Actions workflow outcomes and save aggregate counts."""

import argparse
import calendar
from datetime import date, datetime, timezone
import json
from pathlib import Path
import re
import subprocess
import tempfile
import time

SNAPSHOTS = Path(__file__).resolve().parent.parent.parent / "site/src/research/snapshots"
REPOS = (
    "apache/arrow",
    "astral-sh/ruff",
    "denoland/deno",
    "dotnet/runtime",
    "react/react",
    "grafana/grafana",
    "home-assistant/core",
    "huggingface/transformers",
    "nodejs/node",
    "numpy/numpy",
    "pandas-dev/pandas",
    "prometheus/prometheus",
    "python/cpython",
    "rails/rails",
    "rust-lang/rust",
    "spring-projects/spring-boot",
    "tailwindlabs/tailwindcss",
    "vercel/next.js",
    "vitejs/vite",
    "vuejs/core",
)
PER_PAGE = 100
LIMIT = 200
BINARY = {"success", "failure"}
RUN_FIELDS = """{id, event, status, conclusion, run_attempt, created_at,
                 repo: .repository.full_name, private: .repository.private}"""
PAGE_FIELDS = "{total_count, workflow_runs: [.workflow_runs[] | " + RUN_FIELDS + "]}"


def month_range(month):
    if not isinstance(month, str) or not re.fullmatch(r"[0-9]{4}-[0-9]{2}", month):
        raise ValueError("expected YYYY-MM")
    start = date.fromisoformat(f"{month}-01")
    end = start.replace(day=calendar.monthrange(start.year, start.month)[1])
    if end >= datetime.now(timezone.utc).date():
        raise ValueError("choose a closed UTC month")
    return f"{start}..{end}"


def validate_snapshot(data, month):
    """Validate before writing, when testing committed files and before publication."""
    month_range(month)
    keys = {"month", "version", "limitPerRepo", "collectedAt", "repositories"}
    if not isinstance(data, dict) or set(data) != keys or data["month"] != month:
        raise ValueError("invalid snapshot fields or month")
    if (type(data["version"]) is not int or data["version"] != 1
            or type(data["limitPerRepo"]) is not int or data["limitPerRepo"] != LIMIT):
        raise ValueError("unsupported snapshot version or sample limit")
    stamp = data["collectedAt"]
    fmt = "%Y-%m-%dT%H:%M:%SZ"
    try:
        collected = datetime.strptime(stamp, fmt).replace(tzinfo=timezone.utc)
    except (TypeError, ValueError):
        raise ValueError("invalid collection timestamp") from None
    if (collected.strftime(fmt) != stamp or collected.strftime("%Y-%m") <= month
            or collected > datetime.now(timezone.utc)):
        raise ValueError("unexpected collection date")

    rows = data["repositories"]
    fields = {"sampled", "runs", "initialFailures", "finalFailures",
              "retriedFailures", "recovered", "reruns"}
    if not isinstance(rows, list) or len(rows) != len(REPOS):
        raise ValueError("incomplete repository cohort")
    for repo, row in zip(REPOS, rows):
        if not isinstance(row, dict) or set(row) != fields | {"repo"} or row["repo"] != repo:
            raise ValueError("unexpected repository or fields")
        if any(type(row[k]) is not int or row[k] < 0 for k in fields):
            raise ValueError("expected nonnegative integer counts")
        if not (row["recovered"] <= row["retriedFailures"] <= row["initialFailures"]
                <= row["runs"] <= row["sampled"] <= LIMIT):
            raise ValueError("inconsistent sample counts")
        # Only a rerun of a first-attempt success can add a new final failure.
        retried_successes = row["reruns"] - row["retriedFailures"]
        new_failures = row["finalFailures"] - (row["initialFailures"] - row["recovered"])
        if not 0 <= new_failures <= retried_successes <= row["runs"] - row["initialFailures"]:
            raise ValueError("inconsistent rerun outcomes")
    if not any(row["runs"] for row in rows):
        raise ValueError("no eligible runs")


class GitHub:
    def __init__(self):
        self.remaining = 500

    def __call__(self, path, fields):
        for attempt in range(3):
            if not self.remaining:
                raise RuntimeError("request budget exhausted")
            self.remaining -= 1
            try:
                response = subprocess.run(
                    ["gh", "api", "--hostname", "github.com", "--method", "GET",
                     path, "--jq", fields],
                    capture_output=True, timeout=45,
                )
            except subprocess.TimeoutExpired:
                pass
            else:
                if response.returncode == 0:
                    return json.loads(response.stdout)
                # Never print raw API output, including errors and request paths.
                if not re.search(rb"HTTP 5[0-9]{2}", response.stderr):
                    raise RuntimeError("GitHub API failed; check gh access and rate limits")
            if attempt < 2:
                time.sleep(2 ** attempt)
        raise RuntimeError("GitHub API unavailable after three attempts")


def validate_run(run, repo, month):
    if not (run["repo"] == repo and run["private"] is False
            and run["event"] == "pull_request" and run["status"] == "completed"
            and run["created_at"].startswith(month + "-")
            and type(run["id"]) is int and run["id"] > 0
            and type(run["run_attempt"]) is int and run["run_attempt"] > 0
            and isinstance(run["conclusion"], str) and run["conclusion"]):
        raise ValueError("unexpected workflow run")
    try:
        datetime.strptime(run["created_at"], "%Y-%m-%dT%H:%M:%SZ")
    except ValueError:
        raise ValueError("invalid workflow creation timestamp") from None


def sample(api, repo, month):
    endpoint = f"repos/{repo}/actions/runs"
    query = (f"event=pull_request&status=completed&created={month_range(month)}"
             f"&exclude_pull_requests=true&per_page={PER_PAGE}")
    runs = []
    total = None
    for page in range(1, LIMIT // PER_PAGE + 1):
        response = api(f"{endpoint}?{query}&page={page}", PAGE_FIELDS)
        if type(response["total_count"]) is not int or response["total_count"] < 0:
            raise ValueError("missing workflow total")
        if total is None:
            total = response["total_count"]
        batch = response["workflow_runs"]
        expected = min(PER_PAGE, total - len(runs))
        if total != response["total_count"] or not isinstance(batch, list) or len(batch) != expected:
            raise ValueError("incomplete or changing workflow page")
        for run in batch:
            validate_run(run, repo, month)
            if runs and run["created_at"] > runs[-1]["created_at"]:
                raise ValueError("unexpected workflow ordering")
            runs.append(run)
        if len(runs) == total:
            break
    if len({run["id"] for run in runs}) != len(runs):
        raise ValueError("duplicate workflow run")

    counts = dict(repo=repo, sampled=len(runs), runs=0, initialFailures=0,
                  retriedFailures=0, recovered=0, finalFailures=0, reruns=0)
    for run in runs:
        final = run["conclusion"]
        if final not in BINARY:
            continue
        retried = run["run_attempt"] > 1
        first = run
        if retried:
            first = api(f"{endpoint}/{run['id']}/attempts/1?exclude_pull_requests=true",
                        RUN_FIELDS)
            validate_run(first, repo, month)
            if first["id"] != run["id"] or first["run_attempt"] != 1:
                raise ValueError("mismatched first attempt")
        if first["conclusion"] not in BINARY:
            continue
        counts["runs"] += 1
        counts["reruns"] += int(retried)
        counts["finalFailures"] += int(final == "failure")
        if first["conclusion"] == "failure":
            counts["initialFailures"] += 1
            counts["retriedFailures"] += int(retried)
            counts["recovered"] += int(final == "success")
    return counts


def collect(month, api, directory=SNAPSHOTS):
    month_range(month)
    rows = []
    for repo in REPOS:
        print(f"{month}  {repo}", flush=True)
        rows.append(sample(api, repo, month))
    snapshot = {
        "version": 1,
        "month": month,
        "collectedAt": datetime.now(timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ"),
        "limitPerRepo": LIMIT,
        "repositories": rows,
    }
    validate_snapshot(snapshot, month)
    directory.mkdir(exist_ok=True, parents=True)
    target = directory / f"{month}.json"
    with tempfile.TemporaryDirectory(dir=directory) as staging:
        temp = Path(staging) / target.name
        temp.write_text(json.dumps(snapshot, indent=2) + "\n", encoding="utf-8")
        temp.replace(target)
    print(f"Wrote {target}")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("month", metavar="YYYY-MM")
    args = parser.parse_args()
    try:
        collect(args.month, GitHub())
    except (OSError, RuntimeError, ValueError, KeyError, TypeError, AttributeError) as exc:
        parser.exit(1, f"Collection stopped: {exc}\n")
