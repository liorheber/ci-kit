# Prove development results

Measured on 27 December 2026. The [command guide](prove.md) explains how to run the tool. The final evaluation is pending.

## Blind development comparison

Independent evaluators selected 14 public fixes before running the tool. Each fix passed a separate regression assertion. Its parent failed that assertion. The evaluators kept the assertions out of the comparison repositories, ran the fixed version first and checked that a replay demonstrated the particular regression. A difference in related data alone did not qualify.

| Language | Confirmed fixes | Default hits | Default plus chosen hits |
| --- | ---: | ---: | ---: |
| Python | 6 | 3 | 5 |
| JavaScript | 5 | 1 | 5 |
| Go | 3 | 1 | 3 |
| Total | 14 | 5 | 13 |

The comparison used the same frozen Linux arm64 executable and same source pair in both arms. The second arm added `--chosen calls.jsonl` to the first command. Independent input selectors saw public production snippets from both revisions without tests or answers. They chose up to 25 calls per case. The CLI did not call a model. At least one exact replay per qualifying hit was verified in a fresh offline VM. One Python case was inconclusive in both arms.

These were small, deliberately selected functional changes. Some snapshots contained only the production entry point and manifest. A legacy Go package used identical module metadata on both sides. Existing tests were available in some projects. No TypeScript fixes were in this sample. An earlier build had already been evaluated on these cases, and the builders received aggregate results. Keep this cohort out of any final score.

The combined arm's CLI time had a median of 5.96 seconds and maximum of 11.92 seconds. Sorted milliseconds were 500, 549, 4496, 5107, 5228, 5290, 5747, 6166, 7393, 7431, 7715, 7755, 8593 and 11923. This excludes input selection, VM startup and independent checks. The full evaluation charges unsupported runs and timeouts and measures runner startup. Typical PR latency remains unverified.

## Coverage and noise

The custodian started with 34 refactors whose independent tests passed on both revisions. Four were excluded by a sensitivity screen. The custodian selected 20 from the remaining 30 by language, without using earlier CLI results. Fresh agents chose 221 calls from before-and-after production snippets. The evaluator restored file paths from its private manifest. R10 compared 177 chosen inputs and 4,775 inputs in total, reaching 96 of 113 targets.

There were zero reports, 14 unchanged, three partial and three inconclusive. All three uncovered cases had unsupported chosen and generated calls. Treating six unresolved controls conservatively gives an upper bound of 6/20 against the target of 1/20. The CLI median over all 20 was 674.5 ms and maximum was 32.29 seconds. These controls are a supplementary subset of the 100, not additional independent cases.

On 100 refactor controls from 25 projects an earlier build exercised 42 cases, up from 11 on the first build. It compared 2,660 inputs across 110 of 395 targets. There were zero change reports, 28 unchanged results, 14 partial and 58 inconclusive. Independent tests passed on both sides of 34 of 48 pairs checked. The other labels have less support. An untested path provides no assurance about noise.

## Testora

Independent checks established functional differences on eight of ten runnable [Testora](https://github.com/michaelpradel/Testora) PRs. Native dependencies blocked 34 more, including every unintended-change label. Two PRs were excluded. An earlier build missed all eight confirmed differences. The paired R10 run used identical source pairs in both arms.

| R10 input policy | Matched assertions | Targets exercised | Calls compared | Median CLI time |
| --- | ---: | ---: | ---: | ---: |
| Default | 0/8 | 69/123 | 2,790 | 1.20 s |
| Default plus chosen | 3/8 | 88/148 | 3,067 | 4.38 s |

The target and call counts and timings cover all ten PRs. Chosen inputs can add targets. The second arm compared 145 of 183 supplied calls. Six PRs produced 154 differences. An evaluator replayed one example per reporting PR in a fresh guest. All six examples reproduced, but only three PRs showed the behavior the independent assertion checked. The other three concerned related behaviors. This check does not measure precision or the quality of PR mention matching.

## Synthetic checks

The [synthetic harness](../scripts/prove-trial/README.md) reproduced 12 expected witnesses. Of 24 controls, 23 were clean and one was inconclusive. These examples check implementation behavior and carry no weight in the real-project score.

## Verification references

The development executable corresponds to the changes in `a106e95`. These SHA-256 digests identify the frozen evaluation records. Selection manifests and per-case reports stay in independent custody.

| Record | SHA-256 |
| --- | --- |
| Paired executable R10 | `fac64bd13c32e7bb22361b36a3f57617593d99e9cbdbe3825b017fa9fd390269` |
| Python selection | `9a28ad153fda3639ed1a09167fce41b74aa3337cd1cf39f8e5e9bd0173f2d16d` |
| JavaScript selection | `72931fc0004b5c0baab7c3d570100339a73c4083c019ffed7559adca7301563c` |
| Go selection | `d047fbd8a8514c3bc0e291c6ea87ec7f34269e2c0c4d21245bd7d93429fec368` |
| Paired refactor subset R10 | `0f83bce91819126316c762fdaa233a5decea6ebf90d3a8b3507189a1df301235` |
| Refactor aggregate R5 | `fe07a4bd8a1248f9f41c4bada3fbe5775aa7d13266c7fe106456e6b030fa989e` |
| Testora aggregate R10 | `ea1b4d371b4beba02755661c06b3ead52a337d8c4b14a6e91587bf7d39dbab27` |
| Testora aggregate R2 | `2e2f603496dc01744c575e2c27c75f42a38b2e1be7390fbe8920dbad879f59e7` |

## Final check

The [sealed evaluator](../scripts/prove-eval/README.md) needs at least 300 independently confirmed fixes from BugsInPy, BugsJS and eligible Go projects, plus 100 controls. The current candidate set has 207 confirmed eligible fixes after excluding development cases. Go fixes must postdate December 2026. Freeze a new selection, exact toolchains and input policy before scoring. Keep held-out tests away from input selectors and building agents. Count unverifiable controls against the noise gate.
