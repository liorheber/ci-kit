"""Offline, aggregate-only observation of one repository on a disposable Linux VM."""
import argparse
import base64
from collections import Counter
import json
import os
from pathlib import Path
import re
import subprocess
import sys
import tempfile
import time


def require(ok):
    if not ok:
        raise ValueError


def cohort(index):
    rows = []
    pairs = set()
    with index.open("rb") as stream:
        for line in stream:
            row = json.loads(line)
            require(set(row) == {"base", "head", "control"} and type(row["control"]) is bool)
            pair = row["base"], row["head"]
            require(all(re.fullmatch("[0-9a-f]{40}|[0-9a-f]{64}", sha) for sha in pair))
            require(pair not in pairs and pair[0] != pair[1])
            pairs.add(pair)
            rows.append(row)
    require(rows)
    return rows


class Number(str):
    """Keep exact numeric spelling, including -0 and large exponents."""


def decode(data):
    return json.loads(data, parse_int=Number, parse_float=Number)


def evidence(value):
    # Preserve both JSON types and insertion order. A numeric string must
    # never equal a number and a boolean must never equal an integer.
    if isinstance(value, dict):
        return dict, [(k, evidence(v)) for k, v in value.items()]
    if isinstance(value, list):
        return list, [evidence(v) for v in value]
    return type(value), value


def checked_case(change, argv):
    # Validate the exact command shape, but never run report text. Preserve
    # property order in the replayed argument bytes, including nested objects.
    prefix = "ci-kit " + " ".join(argv) + " --replay "
    replay = change["replay"]
    require(replay.startswith(prefix))
    token = replay[len(prefix):]
    require(re.fullmatch(r"[a-zA-Z0-9_-]{1,43691}", token))
    data = base64.urlsafe_b64decode(token + "=" * (-len(token) % 4))
    require(base64.urlsafe_b64encode(data).rstrip(b"=") == token.encode())
    args = change["input"].copy()
    args.pop("source", None)
    require(change["path"] and change["function"] and isinstance(args["args"], list))
    expected = dict(path=change["path"], function=change["function"], **args)
    require(evidence(decode(data)) == evidence(expected))
    for value in (change["before"], change["after"]):
        require(value["kind"] in ("throw", "return", "missing") and "value" in value)
    require(evidence(change["before"]) != evidence(change["after"]))
    return data


def runner(binary, repo, home):
    def run(argv, data=None, timeout=120):
        cmd = [binary, *argv, "--cwd", repo, "--timeout", "110s", "--json"]
        if data is not None:
            # Replay one call without exposing reversible arguments in argv.
            cmd.extend(["--recorded-only", "--inputs", "/dev/stdin"])
        result = subprocess.run(cmd, cwd=home, input=data or b"", stdout=subprocess.PIPE,
                                stderr=subprocess.DEVNULL, timeout=timeout,
                                env={"PATH": "/usr/local/bin:/usr/bin:/bin", "HOME": home,
                                     "GIT_ALLOW_PROTOCOL": "", "GIT_NO_LAZY_FETCH": "1",
                                     "GIT_NO_REPLACE_OBJECTS": "1", "GIT_CONFIG_NOSYSTEM": "1"})
        report = decode(result.stdout)
        compared = report["compared"]
        require(type(compared) is Number and compared.isdigit())
        report["compared"] = int(compared)
        return result.returncode, report
    return run


def validate(result, row, sandbox, head_sandbox):
    code, report = result
    require(report["command"] == "prove" and report["base"] == row["base"] and report["head"] == row["head"])
    require(report["base_image"] == sandbox and report["head_image"] == (head_sandbox or sandbox))
    status = report["status"]
    changes = report["changes"]
    require(isinstance(changes, list) and type(report["compared"]) is int and report["compared"] >= len(changes))
    if changes:
        require(status in ("changed", "timeout") and code == 1)
    else:
        require((status, code) in {("unchanged", 0), ("no_targets", 0), ("partial", 2),
                                    ("inconclusive", 2), ("timeout", 2)})
        require(status != "unchanged" or report["compared"] > 0)
    return report


ERRORS = (OSError, ValueError, TypeError, KeyError, AttributeError, RecursionError)


def skip_categories(report):
    # Never include arbitrary case data, including raw skip reasons, in output.
    categories = set()
    skipped = report.get("skipped", [])
    require(isinstance(skipped, list))
    for skip in skipped:
        reason = skip["reason"]
        require(type(reason) is str)
        if reason.endswith("_module_unavailable"):
            categories.add("dependency")
        elif reason.endswith(("_syntax_or_loader", "_execution_failed", "_discovery_failed")):
            categories.add("runtime")
        elif (reason.startswith(("unsupported_", "go_receiver_", "go_argument_", "go_snapshot_", "go_result_"))
              or reason == "asymmetric_unsupported"):
            categories.add("unsupported")
        elif reason in ("indirect_exports_only", "no_changed_function", "no_inputs"):
            categories.add("discovery")
        elif reason in ("time_budget", "js_timeout", "input_limit"):
            categories.add("budget")
        elif reason in ("base_rejected", "unstable_or_unconfirmed"):
            categories.add(reason)
        else:
            categories.add("other")
    return categories


def summarize(rows, sandbox, run, head_sandbox=None):
    require(head_sandbox is None or re.fullmatch("sha256:[0-9a-f]{64}", head_sandbox))
    require(re.fullmatch("sha256:[0-9a-f]{64}", sandbox))
    counts = Counter(dict.fromkeys(("changed", "unchanged", "partial", "inconclusive", "no_targets",
                                    "timeout", "failure", "changes", "verified_replays", "failed_replays",
                                    "replay_timeouts", "controls", "noisy_controls", "unresolved_controls"), 0))
    durations, charged = [], []
    skips = Counter()
    for row in rows:
        argv = ["prove", "--sandbox", sandbox, "--base", row["base"], "--head", row["head"]]
        if head_sandbox:
            argv.extend(["--head-sandbox", head_sandbox])
        started = time.monotonic()
        changes = []
        try:
            report = validate(run(argv), row, sandbox, head_sandbox)
            skips.update(skip_categories(report))
            status, changes = report["status"], report["changes"]
        except subprocess.TimeoutExpired:
            status = "timeout"
        except ERRORS:
            status = "failure"
        durations.append(round((time.monotonic() - started) * 1000))
        charged.append(durations[-1] if status in ("changed", "unchanged") else 120000)
        counts[status] += 1
        counts["changes"] += len(changes)
        if row["control"]:
            counts["controls"] += 1
            if changes:
                counts["noisy_controls"] += 1
            elif status != "unchanged":
                counts["unresolved_controls"] += 1

        until = time.monotonic() + 120
        for change in changes:
            try:
                data = checked_case(change, argv)
                left = until - time.monotonic()
                if left <= 0:
                    counts["replay_timeouts"] += 1
                    continue
                replay = validate(run(argv, data, left), row, sandbox, head_sandbox)
                if replay["status"] == "timeout":
                    counts["replay_timeouts"] += 1
                    continue
                require(replay["status"] == "changed" and replay["compared"] == 1)
                other, = replay["changes"]
                require(checked_case(other, argv) == data)
                require(all(evidence(change[key]) == evidence(other[key]) for key in ("before", "after")))
                counts["verified_replays"] += 1
            except subprocess.TimeoutExpired:
                counts["replay_timeouts"] += 1
            except ERRORS:
                counts["failed_replays"] += 1
    durations.sort()
    charged.sort()
    at_risk = counts["noisy_controls"] + counts["unresolved_controls"]
    return dict(counts, prs=len(rows), p50_ms=durations[len(rows) // 2],
                p95_ms=durations[(95 * len(rows) - 1) // 100],
                charged_p50_ms=charged[len(rows) // 2],
                charged_p95_ms=charged[(95 * len(rows) - 1) // 100],
                prs_with_skips=dict(sorted(skips.items())),
                control_noise_or_unresolved=at_risk / counts["controls"] if counts["controls"] else None,
                control_noise=counts["noisy_controls"] / counts["controls"] if counts["controls"] else None)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("index", type=Path)
    parser.add_argument("--ci-kit", required=True, type=Path)
    parser.add_argument("--repo", required=True, type=Path)
    parser.add_argument("--sandbox", required=True)
    parser.add_argument("--head-sandbox")
    args = parser.parse_args()
    require(args.ci_kit.is_absolute() and args.repo.is_absolute())
    binary, repo = args.ci_kit.resolve(), args.repo.resolve()
    require(binary.is_file() and os.access(binary, os.X_OK) and repo.is_dir())
    require(not binary.is_relative_to(repo))
    with tempfile.TemporaryDirectory(dir="/tmp") as home:
        print(json.dumps(summarize(cohort(args.index), args.sandbox, runner(binary, repo, home), args.head_sandbox)))


if __name__ == "__main__":
    try:
        main()
    except ERRORS:
        sys.exit("Invalid shadow setup. Check the trusted executable, checkout, index and local image ID.")
