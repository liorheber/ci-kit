"""Local, transparent development trial. No dependencies or external projects."""

import argparse
import json
import os
from pathlib import Path
import shutil
import statistics
import subprocess
import tempfile
import time
from collections import Counter
from dataclasses import dataclass


@dataclass(frozen=True)
class Case:
    name: str
    extension: str
    source: str
    old: str
    new: str
    # A bug needs a concrete example with independently specified results.
    # These examples are only used after discovery, never in the repository.
    witness: tuple = ()


P = "def check"
J = "export function check"
G = "package demo\nfunc check"
CASES = [
    Case("clamp", "py", P + "(n: int): return @", "max(0, min(n, 10))",
         "0 if n < 0 else (10 if n > 10 else n)"),
    Case("spaces", "py", P + "(text: str): return @", "text.strip()",
         "text.lstrip().rstrip()"),
    Case("dict-order", "py", P + "(n: int): return @",
         "{'left': n, 'right': -n}", "{'right': -n, 'left': n}"),
    Case("error-copy", "py", P + "(n: int):\n    if n < 0: raise ValueError('@')\n    return n",
         "negative", "expected non-negative"),
    Case("list-mutation", "py", P + "(items: list):\n    @\n    return len(items)",
         "items.reverse()", "items[:] = items[::-1]"),
    Case("cwd", "py", "import os\nfrom pathlib import Path\n" + P + "(): return @",
         "os.getcwd()", "str(Path.cwd())"),
    Case("random", "py", "import random\n" + P + "(): return @",
         "random.random()", "float(random.random())"),
    Case("modulo", "mjs", J + "(n) {return @}", "n % 3 === 0", "!(n % 3)"),
    Case("object-order", "mjs", J + "(name) {return @}",
         "{name, size: name.length}", "{size: name.length, name}"),
    Case("async", "mjs", "export async function check(text) {return @}",
         "await Promise.resolve(text.trim())", "text.trim()"),
    Case("map-copy", "mjs", J + "(items) {return @}",
         "items.map(x => x)", "Array.from(items)"),
    Case("module-location", "mjs", J + "() {return @}",
         "import.meta.url", "new URL(import.meta.url).href"),
    Case("undefined", "mjs", J + "(n) {if (n < 0) return @; return n}",
         "undefined", "void 0"),
    Case("int-interval", "ts", J + "(n: number) {return @}",
         "n >= 1 && n <= 9", "!(n < 1 || n > 9)"),
    Case("nullable", "ts", J + "(name: string) {return @}",
         "name === '' ? 'guest' : name", "name || 'guest'"),
    Case("in-place-sort", "ts", J + "(items: number[]) {@; return items.length}",
         "items.sort((a,b) => a - b)", "items.sort((x,y) => x - y)"),
    Case("sum", "ts", J + "(items: number[]) {@}",
         "return items.reduce((a,b) => a+b, 0)",
         "let s=0; for(const x of items) s+=x; return s"),
    Case("boolean", "ts", J + "(flag: boolean) {return @}",
         "flag === true", "!!flag"),
    Case("divisible", "go", G + "(n int) bool {return @}", "n % 2 == 0", "n & 1 == 0"),
    Case("map-order", "go", G + "(n int) map[string]int {return map[string]int{@}}",
         '"a":n,"b":-n', '"b":-n,"a":n'),
    Case("multiple-returns", "go", G + "(n int) (int,bool) {@}",
         "return n,n>3", "ok := 3<n; return n,ok"),
    Case("increment", "go", G + "(xs []int) {for i:= range xs { @ }}",
         "xs[i]++", "xs[i] = xs[i] + 1"),
    Case("trim-prefix", "go", 'package demo\nimport "strings"\nfunc check(s string) string {@}',
         'return strings.TrimPrefix(s,"/")',
         'if strings.HasPrefix(s,"/") {return s[1:]}; return s'),
    Case("cwd-go", "go", 'package demo\nimport "os"\nfunc check() string {@}',
         'p,_:=os.Getwd(); return p', 'dir,_:=os.Getwd(); return dir'),

    Case("tax-cutoff", "py", P + "(n: int): return n + (5 if n @ 71 else 0)",
         ">=", ">", ([71], 76, 71)),
    Case("newline", "py", P + "(text: str): return text.@()", "strip", "lstrip",
         ([" a "], "a", "a ")),
    Case("missing-key", "py", P + "(data: dict): return data.get('retry', @)",
         "3", "0", ([{}], 3, 0)),
    Case("offset-window", "py", P + "(start: int, end: int): return max(0, end-start@)",
         "+1", "", ([1, 1], 1, 0)),
    Case("interior-csv", "mjs", J + "(text) {return text.split('@').length}",
         ",", ";", (["a,b"], 2, 1)),
    Case("truncated-id", "mjs", J + "(name) {return name.slice(0,@)}",
         "3", "2", (["abc"], "abc", "ab")),
    Case("async-threshold", "mjs", "export async function check(n) {return Promise.resolve(n @ 39)}",
         "<", "<=", ([39], False, True)),
    Case("first-item", "ts", J + "(items: number[]) {return items[@] ?? 0}",
         "0", "1", ([[1, 2]], 1, 2)),
    Case("floor", "ts", J + "(n: number) {return Math.@(n)}",
         "floor", "ceil", ([0.5], 0, 1)),
    Case("shipping", "go", G + "(n int) int {if n @ 157 {return 0}; return 6}",
         ">=", ">", ([157], 0, 6)),
    Case("bucket", "go", G + "(n int) int {if n < 1 {return 0}; return (n+@)/10}",
         "9", "8", ([1], 1, 0)),
    Case("range-end", "go", G + "(n int) bool {return 5 <= n && n @ 19}",
         "<", "<=", ([19], False, True)),
]


def child_environment():
    # Parent Git variables can escape the temporary repo when running from a hook.
    env = {k: os.environ[k] for k in ("PATH", "HOME", "TMPDIR", "TEMP", "TMP", "SYSTEMROOT",
                                      "WINDIR", "PATHEXT", "VOLTA_HOME", "GOCACHE", "GOMODCACHE")
           if k in os.environ}
    env.update(GIT_CONFIG_NOSYSTEM="1", GIT_CONFIG_GLOBAL=os.devnull,
               GIT_AUTHOR_DATE="2000-01-01T00:00:00Z", GIT_COMMITTER_DATE="2000-01-01T00:00:00Z")
    return env


def git(repo, *args):
    return subprocess.check_output(
        ["git", "-C", repo, "-c", "user.name=Trial", "-c", "user.email=trial@example.invalid",
         "-c", "commit.gpgsign=false", "-c", "core.hooksPath=" + os.devnull, *args],
        text=True, env=child_environment(),
    ).strip()


def fixture(repo, case):
    git(repo, "init", "-q")
    filename = "example." + case.extension
    for body in (case.old, case.new):
        (repo / filename).write_text(case.source.replace("@", body) + "\n", encoding="utf-8")
        git(repo, "add", filename)
        git(repo, "commit", "-qm", "fixture")
    return git(repo, "rev-parse", "HEAD^"), git(repo, "rev-parse", "HEAD")


def prove(repo, binary, base, head, token=None):
    args = [binary, "prove", "--trust", "--base", base, "--head", head, "--json"]
    if token:
        args.extend(["--replay", token])
    try:
        result = subprocess.run(args, cwd=repo, capture_output=True, text=True,
                                timeout=125, env=child_environment())
    except subprocess.TimeoutExpired:
        return {"status": "timeout", "changes": [], "compared": 0}
    if result.returncode not in (0, 1, 2) or not result.stdout:
        return {"status": "error", "changes": [], "compared": 0}
    report = json.loads(result.stdout)
    if report["base"] != base or report["head"] != head:
        raise RuntimeError("incorrect revision pair")
    return report


def same(left, right):
    # Python would otherwise equate JSON false with 0 and true with 1.
    return json.dumps(left, sort_keys=True) == json.dumps(right, sort_keys=True)


def match(change, case):
    args, old, new = case.witness
    return (change["function"] == "check" and change["path"] == "example." + case.extension
            and same(change["input"]["args"], args) and not change["input"].get("kwargs")
            and same(change["before"], {"kind": "return", "value": old})
            and same(change["after"], {"kind": "return", "value": new}))


def classify(report, case, repo, binary, base, head):
    changes = report["changes"]
    covered = report["status"] == "unchanged" and report["compared"] > 0
    if not case.witness:
        if changes:
            return "noisy"
        return "clean" if covered else "uncovered"
    for change in changes:
        if match(change, case):
            token = change["replay"].split(" --replay ")[-1]
            replay = prove(repo, binary, base, head, token)
            if len(replay["changes"]) == 1 and match(replay["changes"][0], case):
                return "reproduced"
            return "replay_failed"
    if changes:
        return "different_witness"
    return "missed" if covered else "uncovered"


def run(binary, case):
    with tempfile.TemporaryDirectory(prefix="prove-trial-") as tmp:
        repo = Path(tmp)
        base, head = fixture(repo, case)
        start = time.monotonic()
        report = prove(repo, binary, base, head)
        elapsed = round((time.monotonic() - start) * 1000)
        return {
            "name": case.name, "language": case.extension,
            "kind": "bug" if case.witness else "control",
            "result": classify(report, case, repo, binary, base, head),
            "status": report["status"], "calls": report["compared"],
            "changes": len(report["changes"]), "wall_ms": elapsed,
            "skips": sorted({s["reason"] for s in report.get("skipped", [])}),
        }


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--binary", default="ci-kit", help="locally built ci-kit executable")
    args = parser.parse_args()
    exe = shutil.which(args.binary)
    if not exe:
        parser.error("build ci-kit and specify --binary")
    binary = Path(exe).resolve()
    rows = [run(binary, case) for case in CASES]
    counts = {kind: Counter(r["result"] for r in rows if r["kind"] == kind)
              for kind in ("control", "bug")}
    times = [r["wall_ms"] for r in rows]
    print(json.dumps({"synthetic": True, "counts": counts, "median_ms": statistics.median(times),
                      "max_ms": max(times), "rows": rows}, indent=2))


if __name__ == "__main__":
    main()
