"""Reproduce the Go test discovery study with Python 3.9+, Git and ci-kit v0.5.0.

Run python3 reproduce.py > run.json. Git downloads two public histories into
temporary directories. No project files are checked out or tests executed.
"""

import json
import subprocess
import tempfile
from collections import Counter
from itertools import islice

ROOTS = {
    "liorheber/ci-kit": "e863c1246edaaaa440564e5347946db725864e55",
    "google/uuid": "0f11ee6918f41a04c201eceeadf612a377bc7fbc",
}


def run(directory, *args):
    return subprocess.check_output(args, cwd=directory, text=True).strip()


def sample(directory, root):
    history = run(directory, "git", "rev-list", "--first-parent", "--no-merges", root)
    for head in history.splitlines():
        parent = run(directory, "git", "rev-parse", head + "^")
        diff = run(directory, "git", "diff", "--name-only", "--no-renames",
                   parent, head, "--", "*.go")
        tests = [path for path in diff.splitlines() if path.endswith("_test.go")]
        sources = [path for path in diff.splitlines() if not path.endswith("_test.go")]
        if len(sources) == len(tests) == 1:
            yield parent, head, sources[0], tests[0]


def measure(directory, repo, parent, head, source, test):
    report = json.loads(run(directory, "ci-kit", "pr-brief", "--json",
                            "--repo", repo, "--base", parent, "--head", head))
    brief = report["brief"]
    target = next(item for item in brief["review_plan"] if item["path"] == source)
    tests = [item["path"] for item in target.get("tests", [])]
    nearby = target.get("nearby_test", {}).get("path")
    result = "direct" if test in tests else "nearby_only" if nearby == test else "miss"
    return {
        "commit": f"https://github.com/{repo}/commit/{head}",
        "base": parent,
        "head": head,
        "source": source,
        "changed_test": test,
        "filename_pair": source[:-3] + "_test.go" == test,
        "test_status": target["test_status"],
        "tests": tests,
        "nearby_test": nearby,
        "scan_limited": brief["scan_limited"],
        "result": result,
    }


def main():
    version = run(None, "ci-kit", "--version")
    if version != f"ci-kit 0.5.0 ({ROOTS['liorheber/ci-kit']})":
        raise SystemExit("Install the official ci-kit v0.5.0 release binary first.")
    runs = []
    for repo, root in ROOTS.items():
        with tempfile.TemporaryDirectory() as directory:
            run(directory, "git", "init", "--quiet")
            run(directory, "git", "fetch", "--quiet", "--no-tags",
                f"https://github.com/{repo}.git", root)
            for change in islice(sample(directory, root), 5):
                runs.append(measure(directory, repo, *change))
    if len(runs) != 10:
        raise SystemExit("Expected five matching commits from each repository.")
    print(json.dumps({
        "version": version,
        "roots": ROOTS,
        "selection": "First five non-merge commits per first-parent history, newest first, changing exactly one Go source file and one Go test file. Ignore non-Go files.",
        "totals": dict(Counter(row["result"] for row in runs)),
        "runs": runs,
    }, indent=2))


if __name__ == "__main__":
    main()
