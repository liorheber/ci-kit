"""Compare automatic discovery with optional live AI on invented projects."""

import argparse
from collections import Counter
from dataclasses import dataclass
import json
import os
from pathlib import Path
import shutil
import statistics
import subprocess
import sys
import tempfile
import time
from typing import Callable

# Reuse only the synthetic trial's isolated Git setup and JSON equality.
sys.path.insert(0, str(Path(__file__).resolve().parents[1] / "prove-trial"))
from trial import Case, child_environment, fixture, same


@dataclass(frozen=True)
class Pair:
    name: str
    extension: str
    source: str
    old: str
    bug: str
    control: str
    witness: Callable


# Each predicate recognizes valid calls that should flip from true to false.
# Only the function source and a replacement for @ enter the fixture.
PAIRS = [
    Pair("express", "py", """def check(parcel: dict):
    if not isinstance(parcel, dict) or parcel.get("service") != "express":
        return False
    grams = parcel.get("grams")
    return type(grams) is int and 0 < grams @""",
         "<= 1750", "< 1750", "< 1751",
         lambda p: isinstance(p, dict) and p.get("service") == "express"
         and type(p.get("grams")) is int and p["grams"] == 1750),
    Pair("repeat-scan", "mjs", """export function check(ids) {
    if (!Array.isArray(ids) || !ids.every(x => Number.isInteger(x) && x >= 100)) return false;
    return @;
}""", "new Set(ids).size < ids.length",
         "ids.some((id, i) => i > 0 && id === ids[i - 1])",
         "ids.some((id, i) => ids.indexOf(id) !== i)",
         lambda ids: isinstance(ids, list) and all(type(x) is int and x >= 100 for x in ids)
         and len(set(ids)) < len(ids) and all(x != y for x, y in zip(ids, ids[1:]))),
    Pair("archive", "ts", """export function check(path: string) {
    if (typeof path !== "string" || !path.startsWith("daily/")) return false;
    return @;
}""", 'path.endsWith(".tar.gz")', 'path.endsWith(".tgz")',
         'path.slice(-7) === ".tar.gz"',
         lambda s: isinstance(s, str) and s.startswith("daily/") and s.endswith(".tar.gz")),
    Pair("seat-packs", "go", """package demo
func check(seats int) bool {
    return seats >= 20 && seats <= 60 && seats @
}""", "% 8 == 0", "% 16 == 0", "& 7 == 0",
         lambda n: type(n) is int and n in (24, 40, 56)),
    Pair("basic-cutoff", "py", "def check(age: int): return type(age) is int and age @",
         ">= 16", "> 16", ">= (8 + 8)", lambda age: type(age) is int and age == 16),
]


def prove(binary, repo, base, head, live=False, token=None):
    env = child_environment()
    cmd = [binary, "prove", "--trust", "--json", "--base", base, "--head", head]
    if live:
        cmd.extend(["--ai","--llm",live])
        if live == "claude-cli":
            for k in ("USER", "LOGNAME", "SHELL", "TERM"):
                if k in os.environ:
                    env[k] = os.environ[k]
        if live == "vercel" and "AI_GATEWAY_API_KEY" in os.environ:
            env["AI_GATEWAY_API_KEY"] = os.environ["AI_GATEWAY_API_KEY"]
    if token:
        cmd.extend(["--replay", token])
    try:
        result = subprocess.run(cmd, cwd=repo, capture_output=True, timeout=125, env=env)
        report = json.loads(result.stdout)
    except subprocess.TimeoutExpired:
        return {"status": "timeout"}
    except ValueError:
        return {"status": "error"}
    if (result.returncode not in (0, 1, 2) or report.get("base") != base
            or report.get("head") != head):
        return {"status": "error"}
    return report


def expected(change, pair):
    call = change["input"]
    # Both Python functions also accept their single parameter by keyword.
    values = call["args"] + list(call.get("kwargs", {}).values())
    return (change["path"] == "example." + pair.extension and change["function"] == "check"
            and set(call) <= {"args", "kwargs", "source"} and len(values) == 1
            and same(change["before"], {"kind": "return", "value": True})
            and same(change["after"], {"kind": "return", "value": False})
            and pair.witness(values[0]))


def classify(report, pair, kind, live, replay):
    changes = report.get("changes", [])
    if kind == "control" and changes:
        return "noisy"
    if live and (report.get("ai", {}).get("status") != "complete"
                 or not report.get("sources", {}).get("ai")):
        return "inconclusive"
    if report["status"] == "unchanged" and report["compared"] > 0:
        return "clean" if kind == "control" else "missed"
    if report["status"] != "changed" or not changes:
        return "inconclusive"
    for change in changes:
        if expected(change, pair):
            token = change["replay"].partition(" --replay ")[2]
            check = replay(token) if token else {}
            if (check.get("status") == "changed" and len(check["changes"]) == 1
                    and expected(check["changes"][0], pair)
                    and same(check["changes"][0]["input"], dict(change["input"], source="replay"))):
                return "reproduced"
            return "replay_failed"
    return "other_difference"


def run(binary, pair, kind, live):
    with tempfile.TemporaryDirectory(prefix="prove-ai-trial-") as tmp:
        repo = Path(tmp)
        case = Case(pair.name, pair.extension, pair.source, pair.old, getattr(pair, kind))
        params = binary, repo, *fixture(repo, case)
        row = {"name": pair.name, "kind": kind, "language": pair.extension}
        for arm in (["default", "ai"] if live else ["default"]):
            start = time.monotonic()
            report = prove(*params, live=live if arm == "ai" else False)
            elapsed = round((time.monotonic() - start) * 1000)
            score = classify(report, pair, kind, arm == "ai", lambda token: prove(*params, token=token))
            result = {"status": report["status"], "result": score, "wall_ms": elapsed,
                      "sources": report.get("sources", {}), "changes": len(report.get("changes", []))}
            if score == "reproduced":
                change = next(c for c in report["changes"] if expected(c, pair))
                result["witness_source"] = change["input"]["source"]
            if arm == "ai":
                result["selection"] = report.get("ai", {"status": "missing"})
            row[arm] = result
        return row


def summarize(rows, live):
    summary = {}
    for arm in (["default", "ai"] if live else ["default"]):
        times = [row[arm]["wall_ms"] for row in rows]
        summary[arm] = {}
        for kind in ("bug", "control"):
            counts = Counter(inconclusive=0)
            counts.update(row[arm]["result"] for row in rows if row["kind"] == kind)
            summary[arm][kind] = counts
        summary[arm].update(median_ms=statistics.median(times), max_ms=max(times))
    if live:
        summary["ai_status"] = Counter(row["ai"]["selection"]["status"] for row in rows)
        summary["gained"] = [row["name"] for row in rows if row["default"]["result"] == "missed"
                             and row["ai"].get("witness_source") == "ai"]
        summary["lost"] = [row["name"] for row in rows if row["default"]["result"] == "reproduced"
                           and row["ai"]["result"] == "missed"]
    return summary


def main():
    parser = argparse.ArgumentParser(description=__doc__, allow_abbrev=False)
    parser.add_argument("--binary", default="ci-kit")
    parser.add_argument("--live", nargs="?", const="vercel", choices=["vercel","claude-cli"],
                        help="also send invented fixture code to the selected provider via prove --ai")
    args = parser.parse_args()
    exe = shutil.which(args.binary)
    if not exe:
        parser.error("build ci-kit and specify --binary")
    rows = [run(Path(exe).resolve(), pair, kind, args.live)
            for pair in PAIRS for kind in ("bug", "control")]
    print(json.dumps({"synthetic": True, "live": args.live,
                      "summary": summarize(rows, args.live), "rows": rows}, indent=2))


if __name__ == "__main__":
    main()
