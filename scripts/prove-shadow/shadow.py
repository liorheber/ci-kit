"""Offline, aggregate-only observation of one repository on a disposable Linux VM."""
import argparse
import base64
from collections import Counter
from contextlib import contextmanager
import json
import os
from pathlib import Path
import re
import stat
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
            keys = {"base", "head", "control"}
            if "selection_ms" in row:
                keys.update(("selection_ms", "proposal_count"))
                require(type(row["selection_ms"]) is int and 0 < row["selection_ms"] < 2**63)
                require(type(row.get("proposal_count")) is int and 0 <= row["proposal_count"] <= MAX_PROPOSALS)
            require(set(row) == keys and type(row["control"]) is bool)
            require(not rows or set(rows[0]) == keys)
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


def count(value):
    # decode preserves wire numbers as Number. Reject booleans, strings and
    # negative or fractional counters before updating any cohort totals.
    if type(value) is Number and value.isdigit():
        value = int(value)
    require(type(value) is int and value >= 0)
    return value


def evidence(value):
    # Preserve both JSON types and insertion order. A numeric string must
    # never equal a number and a boolean must never equal an integer.
    if isinstance(value, dict):
        return dict, [(k, evidence(v)) for k, v in value.items()]
    if isinstance(value, list):
        return list, [evidence(v) for v in value]
    return type(value), value


def checked_case(change, argv, layout=()):
    # Validate the exact command shape, but never run report text. Preserve
    # property order in the replayed argument bytes, including nested objects.
    prefix = "ci-kit " + " ".join(argv) + " --replay "
    replay = change["replay"]
    require(replay.startswith(prefix))
    suffix = " " + " ".join(layout) if layout else ""
    require(replay.endswith(suffix))
    token = replay.removesuffix(suffix)[len(prefix):]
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


def child_env(home):
    return {"PATH": "/usr/local/bin:/usr/bin:/bin", "HOME": home,
            "GIT_ALLOW_PROTOCOL": "", "GIT_NO_LAZY_FETCH": "1",
            "GIT_NO_REPLACE_OBJECTS": "1", "GIT_CONFIG_NOSYSTEM": "1"}


def clean_checkout(repo, home):
    def git(*args):
        result = subprocess.run(["git", "--no-optional-locks", *args], cwd=repo,
                                stdin=subprocess.DEVNULL, stdout=subprocess.PIPE,
                                stderr=subprocess.DEVNULL, env=child_env(home), timeout=30)
        require(result.returncode == 0)
        return result.stdout

    require(git("rev-parse", "--show-toplevel") == os.fsencode(repo) + b"\n")
    require(not git("status", "--porcelain", "--untracked-files=normal", "--ignore-submodules=none"))


MAX_PROPOSALS = 8 << 20


@contextmanager
def archive(directory, repo, rows):
    if directory is None:
        yield None
        return
    # Require a canonical path so intermediate symlinks cannot redirect the archive.
    require(directory.is_absolute() and directory.resolve(strict=True) == directory)
    require(not directory.is_relative_to(repo))
    fd = os.open(directory, os.O_DIRECTORY | os.O_NOFOLLOW)
    try:
        def name(row):
            return row["base"] + "-" + row["head"] + ".jsonl"

        def check(info):
            require(stat.S_ISREG(info.st_mode) and info.st_nlink == 1 and info.st_size <= MAX_PROPOSALS)

        # Check every pair before starting. Recheck the opened file and bound
        # the read, keeping only one PR's calls in memory at a time.
        for row in rows:
            check(os.stat(name(row), dir_fd=fd, follow_symlinks=False))

        def read(row):
            flags = os.O_RDONLY | os.O_NOFOLLOW | os.O_NONBLOCK
            with os.fdopen(os.open(name(row), flags, dir_fd=fd), "rb") as stream:
                info = os.fstat(stream.fileno())
                check(info)
                data = stream.read(MAX_PROPOSALS + 1)
                require(len(data) == info.st_size and (not data or data.strip()))
                return data

        yield read
    finally:
        os.close(fd)


def runner(binary, repo, home):
    def run(argv, data=None, timeout=120, *, proposals=None):
        cmd = [binary, *argv, "--cwd", repo, "--timeout", "110s", "--json"]
        if proposals is not None:
            require(data is None)
            cmd.extend(["--proposals", "/dev/stdin"])
            data = proposals
        elif data is not None:
            # Replay one call without exposing reversible arguments in argv.
            cmd.extend(["--recorded-only", "--inputs", "/dev/stdin"])
        result = subprocess.run(cmd, cwd=home, input=data or b"", stdout=subprocess.PIPE,
                                stderr=subprocess.DEVNULL, timeout=timeout,
                                env=child_env(home))
        report = decode(result.stdout)
        report["compared"] = count(report["compared"])
        return result.returncode, report
    return run


def coverage_counts(report, explore):
    # A caller observation is not a direct comparison. Cross-check every
    # target against the CLI totals before counting the PR as unchanged.
    def identity(item):
        key = item["path"], item["function"]
        require(all(type(part) is str and part for part in key))
        return key

    rows = report["coverage"]
    require(isinstance(rows, list) and len(rows) == count(report["targets"]))
    changes = Counter(identity(c) for c in report["changes"])
    calls = {}
    indirect = []
    for row in rows:
        key = identity(row)
        require(key not in calls)
        calls[key] = count(row["compared"])
        require(calls[key] <= count(row["inputs"]))
        require(count(row["changes"]) == changes.pop(key, 0) <= calls[key])
        if "entered_via" in row:
            caller = identity(row["entered_via"])
            # The entry overlay is local to a single Go package. A row
            # from another directory or language cannot prove entry.
            require(explore and not calls[key])
            require(caller[0].endswith(".go") and key[0].endswith(".go"))
            require(os.path.dirname(caller[0]) == os.path.dirname(key[0]))
            indirect.append(caller)
    require(not changes and sum(calls.values()) == report["compared"])
    require(all(calls.get(key) for key in indirect))
    exercised = sum(n > 0 for n in calls.values())
    require(exercised == count(report["exercised"]))
    require(report["status"] != "unchanged" or exercised == len(rows))
    require(report["status"] != "no_targets" or not rows)
    return len(rows), exercised, len(indirect)


def validate(result, row, sandbox, head_sandbox):
    code, report = result
    require(report["command"] == "prove" and report["base"] == row["base"] and report["head"] == row["head"])
    require(report["base_image"] == sandbox and report["head_image"] == (head_sandbox or sandbox))
    require("ai" not in report and "ai" not in report.get("sources", {}))
    status = report["status"]
    changes = report["changes"]
    require(isinstance(changes, list) and type(report["compared"]) is int and report["compared"] >= len(changes))
    if changes:
        require(status in ("changed", "timeout") and code == 1)
    else:
        require((status, code) in {("unchanged", 0), ("no_targets", 0), ("partial", 2),
                                    ("inconclusive", 2), ("timeout", 2)})
        require(status != "unchanged" or report["compared"] > 0)
        require(status != "no_targets" or report["compared"] == 0)
    return report


def exploration_counts(report, explore, proposed):
    # prove returns early when there are no targets. Every other explored
    # report includes counters, even when there were no usable seeds.
    if not explore or report["status"] == "no_targets":
        require("exploration" not in report)
        return 0, 0, 0
    stats = report["exploration"]
    attempts = count(stats["attempts"])
    compared = count(stats["compared"])
    changes = count(stats["changes"])
    generated = count(report.get("sources", {}).get("generated", 0))
    require(changes <= compared <= attempts <= 128)
    require(compared <= generated <= report["compared"] - proposed)
    generated_changes = sum(item["input"].get("source") == "generated" for item in report["changes"])
    require(0 <= generated_changes - changes <= generated - compared)
    require(len(report["changes"]) - changes <= report["compared"] - compared)
    return attempts, compared, changes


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
        elif reason.startswith("go_stream_timeout_"):
            categories.add("budget")
        elif (reason.startswith(("go_stream_", "unsupported_", "go_receiver_", "go_argument_", "go_snapshot_", "go_result_"))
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


def summarize(rows, sandbox, run, head_sandbox=None, read_proposals=None, *,
              go_import=None, resolve_js=False, explore=False):
    # Layout flags follow the token in a replay. Only accept values supplied
    # by the operator and require both invocations to use the same settings.
    layout = []
    if go_import is not None:
        require(len(go_import) <= 240 and all(re.fullmatch(r"[A-Za-z0-9_][A-Za-z0-9_.-]*", part)
                and not part.endswith(".") for part in go_import.split("/")))
        layout.extend(["--go-import", go_import])
    if resolve_js:
        layout.append("--resolve-js")
    # The policy describes the entire cohort, including empty archives and
    # runs that finish before exploration. Search flags never enter replay.
    policy = "proposals" if read_proposals is not None else "default"
    if explore:
        policy = "proposals+explore" if read_proposals is not None else "explore"
    initial_flags = layout + (["--explore"] if explore else [])
    require(head_sandbox is None or re.fullmatch("sha256:[0-9a-f]{64}", head_sandbox))
    require(re.fullmatch("sha256:[0-9a-f]{64}", sandbox))
    counts = Counter(dict.fromkeys(("changed", "unchanged", "partial", "inconclusive", "no_targets",
                                    "timeout", "failure", "changes", "verified_replays", "failed_replays",
                                    "replay_timeouts", "controls", "noisy_controls", "unresolved_controls",
                                    "prs_with_proposals", "proposals_loaded", "proposed_compared", "verified_proposed_replays",
                                    "prs_with_exploration", "exploration_attempts", "exploration_compared",
                                    "exploration_changes", "compared", "targets", "exercised", "entered_via"), 0))
    durations, charged, inclusive, through_replay = [], [], [], []
    incomplete_replays = 0
    timed = "selection_ms" in rows[0]
    require(not timed or read_proposals is not None)
    skips = Counter()
    for row in rows:
        argv = ["prove", "--sandbox", sandbox, "--base", row["base"], "--head", row["head"]]
        if head_sandbox:
            argv.extend(["--head-sandbox", head_sandbox])
        proposals = read_proposals(row) if read_proposals else None
        expected = sum(bool(line.strip()) for line in proposals.split(b"\n")) if proposals else 0
        if timed:
            require(row["proposal_count"] == expected)
        if proposals:
            counts["prs_with_proposals"] += 1
        started = time.monotonic()
        changes = []
        try:
            initial_argv = argv + initial_flags
            initial = run(initial_argv, proposals=proposals) if proposals else run(initial_argv)
            report = validate(initial, row, sandbox, head_sandbox)
            proposed = count(report.get("sources", {}).get("proposed", 0))
            loaded = count(report.get("proposals_loaded", 0))
            require(loaded == expected and proposed <= min(loaded, report["compared"]))
            require(sum(1 for item in report["changes"] if item["input"].get("source") == "proposed") <= proposed)
            attempts, compared, found = exploration_counts(report, explore, proposed)
            targets, exercised, entered = coverage_counts(report, explore)
            skips.update(skip_categories(report))
            counts["targets"] += targets
            counts["exercised"] += exercised
            counts["entered_via"] += entered
            counts["compared"] += report["compared"]
            counts["prs_with_exploration"] += int(attempts > 0)
            counts["exploration_attempts"] += attempts
            counts["exploration_compared"] += compared
            counts["exploration_changes"] += found
            counts["proposals_loaded"] += loaded
            counts["proposed_compared"] += proposed
            status, changes = report["status"], report["changes"]
        except subprocess.TimeoutExpired:
            status = "timeout"
        except ERRORS:
            status = "failure"
        durations.append(round((time.monotonic() - started) * 1000))
        charged.append(durations[-1] if status in ("changed", "unchanged") else 120000)
        if timed:
            inclusive.append(charged[-1] + row["selection_ms"])
        counts[status] += 1
        counts["changes"] += len(changes)
        if row["control"]:
            counts["controls"] += 1
            if changes:
                counts["noisy_controls"] += 1
            elif status != "unchanged":
                counts["unresolved_controls"] += 1

        verified_before = counts["verified_replays"]
        until = time.monotonic() + 120
        for change in changes:
            try:
                data = checked_case(change, argv, layout)
                left = until - time.monotonic()
                if left <= 0:
                    counts["replay_timeouts"] += 1
                    continue
                replay = validate(run(argv + layout, data, left), row, sandbox, head_sandbox)
                require("exploration" not in replay and "proposals_loaded" not in replay)
                if replay["status"] == "timeout":
                    counts["replay_timeouts"] += 1
                    continue
                require(replay["status"] == "changed" and replay["compared"] == 1)
                require(coverage_counts(replay, False) == (1, 1, 0))
                other, = replay["changes"]
                require(other["input"].get("source") == "recorded")
                require(checked_case(other, argv, layout) == data)
                require(all(evidence(change[key]) == evidence(other[key]) for key in ("before", "after")))
                counts["verified_replays"] += 1
                if change["input"].get("source") == "proposed":
                    counts["verified_proposed_replays"] += 1
            except subprocess.TimeoutExpired:
                counts["replay_timeouts"] += 1
            except ERRORS:
                counts["failed_replays"] += 1
        # Measure the whole pilot job per PR before computing quantiles.
        # One failed replay makes that PR incomplete even if others passed.
        elapsed = round((time.monotonic() - started) * 1000)
        elapsed = max(elapsed, charged[-1])
        if counts["verified_replays"] - verified_before != len(changes):
            incomplete_replays += 1
            elapsed = max(120000, elapsed)
        through_replay.append(elapsed + row.get("selection_ms", 0))
    through_replay.sort()
    durations.sort()
    charged.sort()
    inclusive.sort()
    at_risk = counts["noisy_controls"] + counts["unresolved_controls"]
    return dict(counts, policy=policy, prs=len(rows), p50_ms=durations[len(rows) // 2],
                p95_ms=durations[(95 * len(rows) - 1) // 100],
                charged_p50_ms=charged[len(rows) // 2],
                charged_p95_ms=charged[(95 * len(rows) - 1) // 100],
                with_selection_p50_ms=inclusive[len(rows) // 2] if timed else None,
                with_selection_p95_ms=inclusive[(95 * len(rows) - 1) // 100] if timed else None,
                with_selection_at_least_120s=sum(ms >= 120000 for ms in inclusive) if timed else None,
                prs_with_unverified_changes=incomplete_replays,
                through_replay_p50_ms=through_replay[len(rows) // 2],
                through_replay_p95_ms=through_replay[(95 * len(rows) - 1) // 100],
                through_replay_at_least_120s=sum(ms >= 120000 for ms in through_replay),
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
    parser.add_argument("--go-import", help="reviewed GOPATH prefix for a legacy Go repository")
    parser.add_argument("--resolve-js", action="store_true", help="resolve extensionless local JS imports")
    parser.add_argument("--explore", action="store_true", help="explore additional calls during initial comparisons")
    parser.add_argument("--proposals-dir", type=Path, help="absolute directory of archived per-pair proposals")
    args = parser.parse_args()
    require(args.ci_kit.is_absolute() and args.repo.is_absolute())
    binary, repo = args.ci_kit.resolve(), args.repo.resolve()
    require(binary.is_file() and os.access(binary, os.X_OK) and repo.is_dir())
    require(not binary.is_relative_to(repo))
    rows = cohort(args.index)
    with tempfile.TemporaryDirectory(dir="/tmp") as home, archive(args.proposals_dir, repo, rows) as read:
        clean_checkout(repo, home)
        result = summarize(rows, args.sandbox, runner(binary, repo, home), args.head_sandbox, read,
                           go_import=args.go_import, resolve_js=args.resolve_js, explore=args.explore)
        clean_checkout(repo, home)
        print(json.dumps(result))


if __name__ == "__main__":
    try:
        main()
    except (*ERRORS, subprocess.TimeoutExpired, RuntimeError):
        sys.exit("Invalid shadow setup. Check the executable, clean checkout, index, proposal archive and image ID.")
