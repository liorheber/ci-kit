# Prove development trial

This is an open, synthetic smoke test for the local CLI. Its cases, generators and results are visible to developers. It cannot establish detection, noise or runtime on real pull requests or replace the independent evaluation.

From the ci-kit root, with Git, Python 3.9+, Node 24 and Go 1.22.2+ on PATH, run

```sh
go build -o /tmp/ci-kit-trial ./cmd/ci-kit
python3 scripts/prove-trial/trial.py --binary /tmp/ci-kit-trial
```

Each case creates a fresh temporary Git repository with two commits, changes one function, runs the installed or specified binary with automatic input discovery, then deletes the repository. Only the invented fixtures in this script run with `--trust`. No network, third-party projects, model credentials or example input files are needed. The script emits one JSON report. A successful script exit means the trial ran, so inspect the counts.

## What the counts mean

The 24 controls exercise equivalent implementations under specific contracts. Inputs are finite JSON numbers, strings, booleans and dense arrays of the declared or implied type. Object results are unordered maps. Python error wording may change while exception classes remain stable. Absolute locations are equivalent relative to each checkout. The random example preserves a distribution and can remain unconfirmed across processes.

- **clean** requires an unchanged report and at least one usable comparison.
- **noisy** means the tool reported at least one difference on that control. Each control counts once.
- **uncovered** includes inconclusive, partially covered and failed comparisons without findings. Report these separately, even when there are zero noisy controls.

Each of the 12 invented bugs has a predeclared input and expected old and new results. These stay outside the fixture. **reproduced** requires automatic discovery of that exact example followed by a fresh replay with both expected results. The script passes the replay token as data without running shell text. **different_witness** means other differences were reported. **replay_failed**, **missed** and **uncovered** are separate outcomes.

The wall clock measures each initial CLI invocation, including its own confirmation work. Fixture creation and the independent replay are excluded. The median and maximum cover all cases, including incomplete comparisons. The tiny single-file fixtures and local compiler caches make these timings unsuitable for estimating typical project latency.
