# Prove development results

Measured on 27 December 2026. The [command guide](prove.md) explains how to run the tool. The final evaluation is pending.

## Follow-up experiments

The [Testora paper](https://arxiv.org/abs/2503.18597) separates reaching a change from deciding if the change was intended. [DiffTestGen](https://arxiv.org/abs/2607.16024) uses feedback about code executed on both revisions to guide further testing. These experiments use those ideas. They measure a match to an independent functional assertion. They cannot determine whether a PR author wanted a particular result.

### Testora with configured objects

The same ten runnable PRs were reused throughout development. Every input selector worked from public production code without the hidden assertions. Later selectors also received edited-line observations and target summaries from earlier builds. Each supplied set covered the entire batch. The evaluator replayed a representative finding on each reporting PR in a fresh guest.

| Build and inputs | Strict matches | Targets exercised | Edited lines observed | Representative replays | Median CLI time |
| --- | ---: | ---: | ---: | ---: | ---: |
| R12 default | 0/8 | 77/123 | 22 | — | 1.35 s |
| R12 with first set | 5/8 | 102/147 | 71 | 7/7 | 4.72 s |
| R12 with first two sets | 7/8 | 121/161 | 116 | 8/8 | 8.24 s |
| R13 default | 0/8 | 77/123 | 22 | — | — |
| R13 with third set alone | 6/8 | 98/148 | 51 | 6/6 | 5.35 s |
| R13 with all three sets | 8/8 | 136/184 | 116 | 8/8 | 8.12 s |

The three sets contained 209, 234 and 236 proposals. The agents spent 77, 90 and 81 seconds choosing calls for whole batches. Individual PR selection times were not measured. A fresh comparison on R11 with the first set matched four assertions in the original environment and five with compatible packages. R12 and R13 used those packages. These measurements compare prepared inputs. They exclude the cost of previous feedback runs, input preparation, VM startup and independent verification.

With all three sets, R13 compared 464 chosen calls and 3,022 generated calls. All 292 reported differences came from chosen calls. Of those, 53 used configured receivers. The longest CLI comparison took 17.62 seconds. The two PRs outside the eight confirmed functional cases were partial. There were 337 edited production lines, including non-executable text. Observing a line does not show whether the result that matters reached the caller. The combined R12 and R13 runs exercised the same lines and differed by one independently verified behavior. Both input selection and the adapter changed.

### Frozen R14 on the original 14 fixes

The evaluators reused the original selections and inputs on the same executable for all three languages. Default detection remained 5/14 and assisted detection remained 13/14. All 13 assisted hits reproduced and matched the original independent checks. The Python arms both observed 15 of 19 executable edited lines. They exposed different numbers of bugs. Two JavaScript edits with bound exports became reachable but were still missed by the default inputs. One Python project remained inconclusive. No TypeScript fixes were included.

| Language | Default hits | Assisted hits | Sorted assisted CLI times (ms) |
| --- | ---: | ---: | --- |
| Python | 3/6 | 5/6 | 626, 637, 6,814, 7,499, 10,641, 11,685 |
| JavaScript | 1/5 | 5/5 | 5,649, 5,784, 6,554, 8,144, 18,649 |
| Go | 1/3 | 3/3 | 9,592, 11,067, 15,528 |

The observed assisted CLI median was 7.82 seconds, with a maximum of 18.65 seconds. These times exclude input choice, guest startup and verification. The independent final scorer uses the upper median and charges unsuccessful runs the full budget. This table gives raw development timings.

### Refactor retest

On the original 100 controls R14 default produced zero reports, exercised 48 cases and covered 174 of 462 targets. The tool made 6,337 comparisons. Only 32 PRs had an unchanged verdict. Sixteen were partial and 52 inconclusive. The median was 366 ms across all 100 cases or 404 ms among exercised cases. The 95th percentile on exercised cases was 12.16 seconds. Rapid failures do not provide evidence of useful latency.

R14 repeated the 20-case subset with the same 221 supplied calls as R10. It exercised 100 of 113 targets and compared 5,057 inputs, including 213 chosen calls. All 20 PRs had usable comparisons. Sixteen were unchanged, three partial and one reported. Two calls in that single reported PR raised different exception types and both replayed exactly. Count that PR as noise. Count the partial outcomes against the conservative gate too, giving 4/20. The CLI median was 538 ms, p95 was 887 ms and maximum was 29,543 ms.

A JavaScript discovery failure on R13 made 64 targets disappear from one control. A large response filled the Node stdout pipe and a synchronous write failed partway through. R14 handles partial writes. The affected run recovered the dropped targets on both guest executions. A local regression test covers discovery of 128 exports and a separate test checks a large UTF-8 recording.

### Wider assisted refactor check

The wider run retained the same 20 controls and screened the other 80. The custodian excluded six during sensitivity screening and assigned 74 to new selectors using production excerpts. These controls have mixed validation. The result cannot certify a noise rate for harmless PRs. It measures the whole process, including cases where an agent or runtime could not supply a comparison.

| Outcome | PRs |
| --- | ---: |
| Unchanged | 27 |
| Reported | 2 |
| Partial | 15 |
| Inconclusive | 43 |
| Rejected input file | 7 |
| Screened out | 6 |

Of 44 PRs with any comparisons, 36 compared a chosen call. Two PRs produced three exact replays. One was the exception case above. The other involved a whitespace-only return difference in a source-reviewed control. Both count as noise. Together with the 71 incomplete cases the conservative count is **73/100**. This is a worst-case bound, not 73 observed reports.

Selectors proposed 1,157 calls. The custodian could map 1,051 to source files. Seven files with unmapped placeholder paths failed input validation. Twenty attempted cases received no proposals and ran with defaults. The tool compared 550 chosen inputs and 7,686 calls in total across 176 of 458 discovered targets. Missing modules affected 31 of 43 inconclusive cases. A subsequent CLI change adds advisory path and identifier checks to the dry run. It did not alter these results.

For the 74 additional cases the custodian measured individual selection, any normalization and VM plus CLI wall time. The median was 5.96 seconds across attempts, including early failures. For the 24 with usable comparisons the median was 7.15 seconds, p95 was 22.83 seconds and the maximum was 43.90 seconds. These are development measurements on controls. The first 20 had no per-PR chooser timing.

### Targeted dependency rerun

Eight of the 31 missing-module cases could use production dependencies already in the offline guests or snapshots. The custodian retried five using `--go-import` and three using `--resolve-js` with the R15 executable. The other 23 needed additional packages. No network downloads were used.

All eight cleared the missing-module failure. Previously none reached comparison. Three Go cases and one JavaScript case now compared calls. Across all eight, two were unchanged, two partial and four inconclusive. There were no reports. The tool exercised 23 of 50 targets, comparing 677 inputs including 37 of 52 selected calls. Median CLI time was 1.24 seconds and median guest wall time was 3.03 seconds. Unsupported inputs, rejected calls, baseline execution failures and missed functions still blocked coverage. This targeted rerun leaves the full R14 results intact.

## Original blind development comparison (R10)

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

R10 corresponds to `a106e95`, R13 to `b3fd824` R14 to `21d6f06` and R15 to `aab1d06`. These SHA-256 digests identify the frozen evaluation records. Selection manifests and per-case reports stay in independent custody.

| Record | SHA-256 |
| --- | --- |
| Executable R15 | `b822db31dd0d7604850cc4b7607beb0b3df0b0583837da81d85db664fd5ac14f` |
| Targeted runtime rerun R15 | `5e5415430219bf015cef20e57c355a9273766540637cb440684f1edabce2cb03` |
| Executable R14 | `d796c762122e030a58f32621b8b9718748698ec6e3edecebc8cc1cfc5a77a44d` |
| Wider assisted refactors R14 | `43ca8932f1c7cf4e8524de192278c294261f8b617957c1239a0285d4e548b2e1` |
| Default refactors R14 | `5501416d63054d1be201b03ebc8bf25b03fa64cfccd522400f1cb684dd00d714` |
| Refactor subset R14 | `420cbfef78b761c59358adbefbad3cc6ef637466339d2390daabb6b0f51a0828` |
| Executable R13 | `98b3458be0ebf1bf51f994ba77ae9a4dadfc9bc5620c73a6a0fc731d507fbe98` |
| Testora aggregate R13 | `8da405aa64827c039731e56df661e482666d7fde198104e85d04935d787fd653` |
| Testora aggregate R12 | `ec460d7c0a16d3cf145f4836a1e4635179bf5e5e75b53d9f0ee5f8ef7fd42cdd` |
| Testora aggregate R11 | `c87aad13f049a1b1c60e7b9429e8a8dce382f222715f8eb31677e52be170a818` |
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
