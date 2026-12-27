"""Compare automatic discovery with optional live AI on invented projects."""

import argparse
from collections import Counter
from dataclasses import dataclass
from functools import lru_cache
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
    structured: bool = False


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


def credit_witness(call):
    if set(call) - {"args", "source", "prior_args", "setup"}:
        return False
    prior = call.get("prior_args", [])
    if "setup" in call:
        if "prior_args" in call or any(set(step) != {"function", "args"}
                                       or step["function"] != "check" for step in call["setup"]):
            return False
        prior = [step["args"] for step in call["setup"]]
    steps = prior + [call["args"]]
    return (2 <= len(prior) <= 4
            and all(len(a) == 1 and type(a[0]) is int and 1 <= a[0] <= 5 for a in steps)
            and sum(a[0] for a in steps) == 11)


def pass_witness(call):
    if (set(call) - {"args", "kwargs", "source", "typed"} or call.get("typed") is not True
            or set(call.get("kwargs", {})) - {"record"}):
        return False
    values = call["args"] + list(call.get("kwargs", {}).values())
    if len(values) != 1 or not isinstance(values[0], dict):
        return False
    record = values[0]
    return record.get("day") == {"$date": "2028-02-29"} and record.get("tag") == {"$bytes": "4142"}


# Separate from the original five pairs. Neither accepts a single plain JSON witness.
EXTENDED = [
    Pair("credit", "mjs", """let balance = 0;
export function check(amount) {
    if (!Number.isInteger(amount) || amount < 1 || amount > 5) return false;
    balance += amount;
    return balance @;
}""", ">= 11", "> 11", "> 10", credit_witness, structured=True),
    Pair("day-pass", "py", """import datetime
def check(record: dict):
    if not isinstance(record, dict):
        return False
    day, tag = record.get("day"), record.get("tag")
    if type(day) is not datetime.date or type(tag) is not bytes:
        return False
    return tag == b"AB" and day @""", "<= datetime.date(2028, 2, 29)",
         "< datetime.date(2028, 2, 29)", "< datetime.date(2028, 3, 1)",
         pass_witness, structured=True),
]


@lru_cache(maxsize=1)
def runtime_path():
    # The Volta shim can recursively launch itself in the adapter's temporary HOME.
    # Resolve Node once outside the timed runs, without passing VOLTA_HOME to prove.
    path = os.environ["PATH"]
    node = shutil.which("node")
    if not node or Path(node).resolve().stem != "volta-shim":
        return path
    runtime = subprocess.check_output(["volta", "which", "node"], env=child_environment(),
                                      text=True, timeout=10).strip()
    if not Path(runtime).is_absolute() or not Path(runtime).is_file() or os.path.samefile(runtime, node):
        raise SystemExit("Put the Node executable before the Volta shim on PATH")
    return os.path.dirname(runtime) + os.pathsep + path


def prove(binary, repo, base, head, live=False, token=None, agent=None, rounds=2):
    env = {"PATH": runtime_path()}
    cmd = [binary, "prove", "--trust", "--json", "--base", base, "--head", head]
    if live:
        cmd.extend(["--ai", "--llm", live, "--ai-rounds", str(rounds)])
        if agent:
            cmd.extend(["--agent", agent])
        if live == "claude-cli":
            for k in ("HOME", "USER", "LOGNAME", "SHELL", "TERM", "TMPDIR"):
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
    if (change["path"] != "example." + pair.extension or change["function"] != "check"
            or not same(change["before"], {"kind": "return", "value": True})
            or not same(change["after"], {"kind": "return", "value": False})):
        return False
    if pair.structured:
        return pair.witness(call)
    # Python functions also accept their single parameter by keyword.
    values = call["args"] + list(call.get("kwargs", {}).values())
    return (set(call) <= {"args", "kwargs", "source"} and len(values) == 1
            and pair.witness(values[0]))


def classify(report, pair, kind, live, replay, agent=None):
    changes = report.get("changes", [])
    if kind == "control" and changes:
        return "noisy"
    if live and (report.get("ai", {}).get("status") != "complete"
                 or report["ai"].get("agent") != agent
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


def run(binary, pair, kind, live, agent=None, rounds=2):
    with tempfile.TemporaryDirectory(prefix="prove-ai-trial-") as tmp:
        repo = Path(tmp)
        case = Case(pair.name, pair.extension, pair.source, pair.old, getattr(pair, kind))
        params = binary, repo, *fixture(repo, case)
        row = {"name": pair.name, "kind": kind, "language": pair.extension}
        for arm in (["default", "ai"] if live else ["default"]):
            start = time.monotonic()
            report = prove(*params, live=live if arm == "ai" else False, agent=agent, rounds=rounds)
            elapsed = round((time.monotonic() - start) * 1000)
            score = classify(report, pair, kind, arm == "ai",
                             lambda token: prove(*params, token=token), agent)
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
    parser.add_argument("--live", nargs="?", const="vercel", choices=["vercel", "claude-cli"],
                        help="also send invented fixture code to the selected provider via prove --ai")
    parser.add_argument("--agent", choices=["fx"], help="use the fx agent in the live arm only")
    parser.add_argument("--ai-rounds", type=int, help="maximum live rounds (1–3, or 1–6 with fx, default 2)")
    parser.add_argument("--extended", action="store_true",
                        help="run only the sequence and typed fixture pairs")
    args = parser.parse_args()
    if not args.live and (args.agent or args.ai_rounds is not None):
        parser.error("--agent and --ai-rounds require --live")
    limit = 6 if args.agent else 3
    if args.ai_rounds is not None and not 1 <= args.ai_rounds <= limit:
        parser.error(f"--ai-rounds must be between 1 and {limit}")
    exe = shutil.which(args.binary)
    if not exe:
        parser.error("build ci-kit and specify --binary")
    runtime_path()
    pairs = EXTENDED if args.extended else PAIRS
    rows = [run(Path(exe).resolve(), pair, kind, args.live, args.agent, args.ai_rounds or 2)
            for pair in pairs for kind in ("bug", "control")]
    report = {"synthetic": True, "live": args.live, "corpus": "extended" if args.extended else "original"}
    if args.live:
        report.update(agent=args.agent, ai_rounds=args.ai_rounds or 2)
    print(json.dumps(dict(report, summary=summarize(rows, args.live), rows=rows), indent=2))


if __name__ == "__main__":
    main()
