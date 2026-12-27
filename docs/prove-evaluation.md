# Prove development results

Measured on 27 December 2026. The [command guide](prove.md) explains how to run the tool. The final evaluation is pending.

## R69 write isolation rerun

Separating write retries from crash recovery restored the missing input on the [same ten merged PRs](#r61-timing-on-merged-pull-requests). Of 716 targets, 321 ran. Prove compared 17,772 calls and reported 1,995 differences. A fresh process reproduced all **139 distinct sampled commands**. The sample combined 89 first changes per PR, file and function with 51 inputs that now gave different results than R63. One input belonged to both groups. All three previous replay failures reproduced their corrected outcomes.

Wall time was 15.87 seconds median and 37.07 seconds maximum before independent replay. These ten PRs have no bug labels. The local binary was built from the R69 source before committing it. Its SHA-256 was `77e3117bf6fd3dc87225adc50c26b83b978f9cee0d0f7a852a0b988a6804f58e`.

The clean Linux arm64 build at `eb3e47a` repeated the R68 control outcomes and 17,502 comparisons exactly. No control triggered write recovery. The staged run still left 39 unresolved. The charged median was 1.973 seconds and p95 was 120 seconds. The binary SHA-256 was `08d3946f62ace5aca5558177c25308ea1726d39384c369cd5c19ceb9ab943b09`. The control aggregate was `b989cec1ef67d1499d01dca34292822a90b60c8f9dd96948c9610b8454599344`.

## R68 combined check

The offline build at `4a2bb14` repeated the 14 previously studied bugs with independent checks and pinned replays. The same 94 attempted controls yielded 61 unchanged, 21 partial and 12 inconclusive. Six exclusions bring the unresolved total to 39. No differences appeared on the 82 controls that reached comparison. Direct coverage remained 436 of 507 targets over 17,502 calls. Three callers reached nine additional Go methods on both commits across two controls. Neither control earned a pass from method entry.

Guest time on attempted controls was 2.14 seconds median, 11.28 seconds p95 and 38.76 seconds maximum. Charging each unresolved case 120 seconds gave an upper median of 3.58 seconds and p95 of 120 seconds.

On the [ten merged PRs](#r61-timing-on-merged-pull-requests), 321 of 716 targets ran. There were 1,977 differences in 17,720 calls. All 89 first changes per PR, file and function replayed exactly. We also verified 47 more inputs whose outcomes differed from R63. Median time was 17.16 seconds and maximum time 37.37 seconds before replay. This run shared the host with the control VMs and other tests. An earlier input outside the retry budget still showed a difference when replayed individually. This prompted separate limits for isolating file writes and recovering crashed workers.

| R68 artifact | SHA-256 |
| --- | --- |
| Linux arm64 binary | `955e5b16a3b0b01aac897f97a3a19a7727b569a238df6436935bd887f9e28890` |
| Python receipt | `9a5b7a1c9cbe64040e9622401c129223edb54f9dadcfb086f6433ef88d2a8a6c` |
| JavaScript receipt | `4debff29f90f275edabec7f6db75853235ae92d0a1dcf6183373b0c7a722097f` |
| Go receipt | `2c6bbbcdf7f7151ae190179db1153dc88b4f4dc109ec39260a30cfeca1ffb116` |
| Control aggregate | `3dd2d20140fd7d9c8d1860121fb3b94b269bc1668b90e9b0614794c5432a22e3` |
| Caller evidence | `1aa1a5e58a93860a8993bca865cb48f992ea6d496862672b8d4add745b32de86` |

## R66 and R67 development checks

The R66 offline binary reproduced all 14 previously studied bugs. Independent checks and fresh replays passed for six Python, five JavaScript and three Go bugs. It made 324, 431 and 572 comparisons respectively.

The staged controls yielded **61 unchanged, 21 partial, 12 inconclusive and six excluded**. There were no reports among the 82 controls that reached comparison. Counting incomplete runs leaves **39 unresolved against a limit of five**. The tool exercised 436 of 507 targets in 17,502 calls. On the 94 attempted controls the median guest time was 1.754 seconds, p95 was 7.906 seconds and the maximum was 36.345 seconds. Charging each unresolved control 120 seconds gives an upper median of 2.337 seconds and p95 of 120 seconds.

Of 71 targets without comparisons, 59 had a rejection from the base. On 44 Go targets at least one input caused a nil pointer panic. Of those, 39 were methods. These counts measure failed attempts. A successful call through another function can show that a method ran, but cannot establish equality of the method itself.

With Claude CLI and fx, R66 reproduced all seven synthetic bugs. Six controls finished clean and one ended with an invalid action after nine matching probes. R67 used structured output. The same seven bugs replayed and all seven controls finished clean. The slowest comparison took 10.383 seconds before independent replay. One repeat cannot establish a reliable failure rate for model output.

| R66 artifact | SHA-256 |
| --- | --- |
| Linux arm64 binary | `95c11882a38850773fb1d4a61f23e5a1c3832c700541019618e1fdd9c4488646` |
| Python receipt | `20ee15e63501112c1de81426697071cdbcb04470bdebec9d1b35b12e3da13ebb` |
| JavaScript receipt | `a772476972ca0e9778c405d0f4ea294c17cf883d7745eadaf9db09098a9ace00` |
| Go receipt | `43bd6e9ca65372e82971b2462f43e3b85944ca6db4a96ac0992991b182945f94` |
| Control aggregate | `5f326271022a02ea23e2cd82ef7d5b01f28d275e054f48ef8f46de329e3e6adb` |
| Rejection aggregate | `f95ae2d6a158dbfc6cc676b3e0b60f5e3a87e387501a5dde0e95ed4afe214494` |

## R65 replay on merged pull requests

On the [same ten PRs](#r61-timing-on-merged-pull-requests), a wider check of `ca1b186` reproduced only 84 of 87 sampled changes. Files written during one probe affected later calls. A new process alone did not clear them.

Build `74c0a16` restored the trusted snapshots after writes and repeated affected calls independently. All 88 sampled commands reproduced their inputs and both outcomes in fresh processes. The sample takes the first change per PR, file and function. It includes a change on #45 that the earlier run missed. Of 716 targets, 321 ran. Prove compared 17,635 inputs and reported 1,969 differences. The other 1,881 commands were outside the sample. Median wall time was 10.49 seconds and maximum time was 26.67 seconds with two offline workers and a warm Go cache. Replay time was separate. No bug labels were assigned.

### Rejected inputs

On `ca1b186`, 59 of 71 unreached targets had at least one suggestion rejected by the base. Rejection was the only obstacle recorded on 38. A separate diagnostic using `--include-rejected` on the 33 partial or inconclusive controls exercised another 59 targets. Thirteen controls finished unchanged under that policy. They remain unresolved under the primary policy.

## R62 development rerun

The default offline CLI on `0d5fa97` reproduced all 14 previously studied fixes. Each input passed an independent outcome check and a fresh replay. No new model requests or sealed examples entered these runs. The Python evaluator used four prior validated witness mappings and two additional assertions. All six Python fixes and all three Go fixes passed their original tests on the fixed revision and failed on the buggy revision.

| Known fixes | Reproduced | Calls compared | Median VM time |
| --- | ---: | ---: | ---: |
| Python | 6/6 | 324 | 1.741 s |
| JavaScript | 5/5 | 431 | 1.332 s |
| Go | 3/3 | 572 | 8.516 s |

These medians exclude separate oracle and replay runs. The sample includes no real TypeScript or Java bugs.

### Refactor controls

On the same 100 refactors as R57, the staged run on `0d5fa97` completed 61 unchanged, up from 60. There were no reports on the 82 controls that reached comparison. **39 remain unresolved against a limit of five.** The 21 partial runs, 12 inconclusive runs and six earlier exclusions all count against the gate.

| Runtime | Targets exercised | Comparisons |
| --- | ---: | ---: |
| Python | 48/58 | 875 |
| JavaScript and TypeScript | 166/171 | 7,627 |
| Go | 222/278 | 9,001 |
| Total | 436/507 | 17,503 |

One previous JavaScript timeout finished unchanged. Following public callers moved one inconclusive refactor to partial. Four new targets ran and no earlier targets were lost. The R59 rerun on `93eae7a` had added 113 comparisons over R57 without changing the number of completed controls.

The 94 attempts used offline Linux arm64 VMs and the existing 17 staged setups. Median elapsed time was 1.247 s, p95 was 4.514 s and the maximum was 31.742 s. Charging unresolved controls 120 s each gives an upper median of 1.969 s and p95 of 120 s. In a separate experiment, 20 dependencies verified against a lockfile let one more module load. The base rejected all calls and that control remained inconclusive.

## R61 timing on merged pull requests

The local pilot used the ten most recent first-parent commits through `3db59d8` that touched a non-test Go file. The selection used Git history alone. Each comparison used the first parent and the entire merged diff. Run `git log --first-parent 3db59d8 -10 --format='%H %P' -- ':(glob)**/*.go' ':(exclude,glob)**/*_test.go'` to recover the pairs.

Two workers ran the default offline CLI from `485610a` in a disposable local checkout under a macOS sandbox with no network or credentials. Wall time includes discovery, compilation with a shared warm Go cache, execution and confirmation. The first change from each reporting PR was independently replayed after timing. Each replay matched both results.

| Merged PR | Seconds | Targets exercised | Calls compared | Confirmed differences |
| --- | ---: | ---: | ---: | ---: |
| [#53](https://github.com/liorheber/ci-kit/pull/53) | 9.034 | 45/62 | 2,038 | 155 |
| [#51](https://github.com/liorheber/ci-kit/pull/51) | 19.004 | 69/95 | 4,538 | 414 |
| [#48](https://github.com/liorheber/ci-kit/pull/48) | 12.075 | 15/57 | 828 | 91 |
| [#46](https://github.com/liorheber/ci-kit/pull/46) | 16.006 | 72/147 | 4,268 | 71 |
| [#45](https://github.com/liorheber/ci-kit/pull/45) | 2.189 | 2/2 | 107 | 0 (partial) |
| [#43](https://github.com/liorheber/ci-kit/pull/43) | 26.636 | 29/38 | 1,200 | 370 |
| [#42](https://github.com/liorheber/ci-kit/pull/42) | 9.422 | 15/33 | 520 | 207 |
| [#40](https://github.com/liorheber/ci-kit/pull/40) | 8.900 | 10/95 | 186 | 136 |
| [#38](https://github.com/liorheber/ci-kit/pull/38) | 19.877 | 54/163 | 2,885 | 420 |
| [#36](https://github.com/liorheber/ci-kit/pull/36) | 3.384 | 10/24 | 1,020 | 26 |

The median was 10.75 s and the maximum was 26.64 s. Prove exercised 321 of 716 targets. The total includes 297 targets without a matching declaration on one side. R58 had exercised 315 of 541 targets before discovery covered moves and one-sided Go files. Differences count inputs, so multiple rows may describe the same behavior. The sample covers one repository and has no independent bug or noise labels. It cannot establish general PR latency or accuracy.

## R58 fx investigation

The [live input trial](../scripts/prove-ai-trial/README.md) used Vercel fx 0.0.21 with Claude CLI, up to three rounds per case, on the code in `311e0d4`. An independent predicate checked each synthetic witness before and after a fresh offline replay. Each bug had a matching harmless edit.

| Synthetic set | Default reproduced | With fx reproduced | Clean controls with fx | Median with fx | Slowest with fx |
| --- | ---: | ---: | ---: | ---: | ---: |
| Original, four languages | 1/5 | 5/5 | 5/5 | 4.63 s | 13.27 s |
| Stateful JS and typed Python | 0/2 | 2/2 | 2/2 | 5.75 s | 6.93 s |

The offline generator supplied one witness. Six came from the agent. Direct Claude selection missed both extended bugs and finished both controls clean. Its plain JSON format cannot express either witness. This comparison tests the combined effect of the agent and its richer inputs. It cannot isolate the benefit of reflection.

In an earlier run three cases had no new agent comparisons. The agent stopped early on two controls and duplicated automatic inputs on a bug. The revised prompt asks for concrete tests of apparent equivalence and less obvious inputs. Duplicate-only rounds can now continue even when the offline generator found a change.

Times include model requests and confirmation. They exclude project setup and independent replay. These examples are public, deliberately constructed and sensitive to model variation. They contribute nothing to the [sealed test](#final-check).

## R57 development checks

The [required job](../actions/prove/README.md) enforces reviewed calls. Discovery outside those calls still needs evaluation. These projects informed development. The [sealed test](#final-check) is pending.

| Known fixes | Default | With archived proposals | Calls compared | With proposals | Gate blocked bug | Gate passed fix |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| Python | 6/6 | 6/6 | 328 | 352 | 6/6 | 6/6 |
| JavaScript | 5/5 | 5/5 | 431 | 468 | 5/5 | 5/5 |
| Go | 3/3 | 3/3 | 572 | 592 | 3/3 | 3/3 |
| Total | 14/14 | 14/14 | 1,331 | 1,412 | 14/14 | 14/14 |

Linux arm64 builds ran inside disposable offline VMs. Each of the 28 hits passed an independent check and a fresh replay. The assisted run compared 86 of 92 archived suggestions. These checks made no new model requests. JavaScript used R54 (`13e14a6`), Python R55 (`d0c190e`) and Go R57 (`4110232`). These runs give no estimate for unseen projects, real TypeScript or Java bugs, or fresh model selection.

For each known fix the evaluator exported one confirmed default replay, checked the input and full base expectation and committed only that JSONL in the temporary fixed base. The contract was absent on both heads. The gate verified its base blob, blocked the bug with exit 1 and passed the fix with exit 0. Gate runs used R54 for JavaScript and R55 for Python and Go. The three Go replays and exported outcomes still matched on R57. This measures enforcement after a witness is known.

| R57 on 100 refactors | Unchanged | Partial | Inconclusive | Excluded | Targets exercised | Compared | Adjusted median |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| Ordinary | 53 | 14 | 27 | 6 | 395/488 | 16,289 | 14.404 s |
| With 17 staged setups | 60 | 21 | 13 | 6 | 432/502 | 17,094 | 9.600 s |

No reports among the 81 staged controls that reached comparison. **40 unresolved exceed the limit of five.** Each partial, inconclusive or excluded control costs 120 seconds in the adjusted distribution. The adjusted p95 was 120 seconds in both runs. Observed p95 across the 94 attempts was 14.404 seconds, including shared VM contention. Typical PR latency remains unknown.

- The staged run left 12 cases with unsupported calls, six with rejected inputs, four missing modules, three timeouts, three execution failures, two indirect exports, two discovery misses and two unstable results. Six more were excluded before execution.
- R54 stopped treating opaque Go results serialized as `{}` as equal. Staged exercised targets fell from 434 to 416. Public getters and HTTP requests recovered 16 targets by R57. Four formerly unchanged controls remain unresolved.
- The same 20 paired controls finished unchanged with and without archived suggestions. Both exercised 142/142 targets. Comparisons rose from 5,917 to 6,020, including 106 of 128 proposals on 18 of 19 projects with inputs. Median time including historical selection was 7.501 seconds and p95 was 13.059 seconds.
- Separately, R54 with `--explore` reported one repeatable helper difference on 12 previously incomplete JavaScript controls. No verified public caller reproduced it. Four were partial and seven inconclusive. Count the report even though the observed caller checked an input condition the generated call violated.
- On R51, ten of 30 incomplete controls ran existing base workloads successfully. Recording added 1,030 comparisons and 21 targets outside the original set. It recovered none of the 40 original missed targets on those ten controls.

[Linux CI](https://github.com/liorheber/ci-kit/actions/runs/52144784935) exercised all three exit codes in Docker with synthetic commits. A separate [synthetic model trial](../scripts/prove-ai-trial/README.md) reproduced one of five bugs offline and all five with Claude CLI. All five controls finished unchanged in both arms. The live run took 5.614 seconds median and 9.462 seconds maximum. These examples do not contribute to the real-project score.

## R51 development checks

These projects informed development. The [sealed evaluation](#final-check) is pending. Linux arm64 build `35de0f5` ran in disposable offline VMs. Each of the 28 hits across both runs passed an independent check of the relevant behavior and a fresh replay pinned to both commits.

| Known fixes | Default | With archived proposals | Default comparisons | Combined comparisons |
| --- | ---: | ---: | ---: | ---: |
| Python | 6/6 | 6/6 | 328 | 352 |
| JavaScript | 5/5 | 5/5 | 431 | 468 |
| Go | 3/3 | 3/3 | 575 | 595 |
| Total | 14/14 | 14/14 | 1,334 | 1,415 |

Prove compared 86 of 92 archived suggestions. No new model requests were made. Fresh selection quality, typical PR latency and results on unseen projects remain unknown. Real TypeScript and Java fixes have no score.

| Same 100 refactors | Unchanged | Partial | Inconclusive | Excluded | Targets exercised | Compared | Adjusted median |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| Ordinary | 56 | 12 | 26 | 6 | 395/488 | 15,700 | 17.215 s |
| With 17 staged setups | 64 | 18 | 12 | 6 | 434/502 | 16,566 | 7.868 s |

There were zero reports among 82 comparable refactors with staged dependencies or runtimes. **36 unresolved exceed the limit of five.** Each partial, inconclusive or excluded case counts against the noise budget and receives 120 seconds. The adjusted p95 was 120 seconds for both setups. Observed p95 across the 94 attempts was 36.069 seconds ordinary and 37.417 seconds staged. Wall times include shared VM contention.

- Staging added 39 exercised targets and 866 comparisons. Compared with R47, the staged run exercised six more targets and retained every previously exercised target. Of the 30 incomplete attempts, nine primarily failed on unsupported calls, six on rejected inputs and four on missing modules. Execution failures and timeouts accounted for three each, discovery misses and indirect exports two each, and instability one.
- The 20 paired controls are a subset. All finished unchanged and exercised 142/142 targets in both arms. Comparisons rose from 5,917 to 6,020 with the archive. Nineteen had proposals, 18 compared at least one, and one ran with default inputs only. Prove compared 106 of 128 proposals. With historical selection time, the assisted median was 7.869 seconds and p95 was 16.575 seconds.
- Two targeted Go retests with `--explore` distinguished direct comparisons from entry through a caller. One exercised 5/25 targets directly and traced three more through channel producers. The other exercised 2/11 directly and traced six more through a public decoder. Both stayed partial.
- [Linux CI](https://github.com/liorheber/ci-kit/actions/runs/52139639344) verified synthetic Docker comparisons, replays and caller evidence. The [subsequent CI run](https://github.com/liorheber/ci-kit/actions/runs/52140488078) includes changes to PR matching, numeric ranking and pilot validation. Those changes are outside the frozen run.

## R47 development checks

R47 (`83abfe3`) matched R46 on the same 14 fixes and 100 refactors. Adjusted upper medians were 9.059 seconds ordinary and 4.090 seconds staged. Observed p95 across 94 attempts was 16.354 and 19.794 seconds. R48 (`d103f32`) retained all Go hits and matched every Go control.

R49 (`fe6c00f`) reached channel producers through state transitions. In one targeted retest, five new callers displaced five unexercised methods at the 24-caller limit. Four of the new callers ran, adding 34 comparisons. R50 (`1cfd15c`) followed text through assignments in Python helpers. The sixth Python fix passed its independent check and fresh replay with default inputs. All 42 Python control runs matched R47.

## R46 development checks

**Keep Prove advisory.** One frozen Linux arm64 build (`15b670d`) ran on previously studied projects in offline VMs. Each hit required a matching independent assertion and a fresh replay pinned to both commits. These projects informed the implementation. The [sealed check](#final-check) is pending.

| Real fixes | Default | With archived proposals | Default comparisons | Combined comparisons |
| --- | ---: | ---: | ---: | ---: |
| Python | 5/6 | 6/6 | 315 | 339 |
| JavaScript | 5/5 | 5/5 | 431 | 468 |
| Go | 3/3 | 3/3 | 575 | 595 |
| Total | 13/14 | 14/14 | 1,321 | 1,402 |

Since R41, default inputs exposed two more JavaScript bugs by varying one option at a time and one more Python bug by following text through helpers. The assisted run compared 86 of 92 archived suggestions. Six threw on the base. No new model calls were made. Fresh selection quality and detection on real TypeScript and Java fixes remain unknown.

| Same 100 refactors | Unchanged | Partial | Inconclusive | Excluded | Targets exercised | Calls compared |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| R43 | 54 | 14 | 26 | 6 | 389/486 | 15,670 |
| R43 with supplemental setup | 61 | 20 | 13 | 6 | 423/499 | 16,457 |
| R46 | 56 | 12 | 26 | 6 | 393/486 | 15,694 |
| R46 with supplemental setup | 64 | 18 | 12 | 6 | 428/500 | 16,524 |

There were no reports. With supplemental setup, 82 refactors reached comparison. Only 64 finished unchanged. **36 unresolved exceed the limit of five** when each partial, inconclusive and excluded control counts against the noise budget.

- Replacing 17 ordinary runs with pinned dependencies or runtime changes enabled 14 more projects to compare at least one call. Eight finished unchanged. Both TypeScript projects finished unchanged on Node 24 with `--resolve-js`. Some original dependency ranges lacked exact pins.
- The 12 inconclusive results included four missing modules, three rejected inputs, two discovery misses and one each for execution failure, timeout and unsupported calls. The 18 partial results included seven unsupported, three rejected, three timed out, two indirect exports, two unstable and one execution failure.
- The upper median across 100 refactors was 8.524 seconds ordinary and 6.451 seconds staged, charging each unresolved case 120 seconds. The adjusted p95 was 120 seconds for both. Observed p95 across 94 attempts was 28.784 and 33.528 seconds respectively. Wall time includes shared VM contention. Typical PR latency is unverified.
- The 20 paired refactors are a subset of the 100. All finished unchanged in both arms, exercising 142/142 targets. With archived suggestions, comparisons rose from 5,917 to 6,020. Prove compared 106 of 128 suggestions. Including historical selection time, the assisted median was 8.697 seconds and p95 was 51.634 seconds.

R43 (`1c133f1`) exposed 12/14 with default inputs and 14/14 with the archive. `--explore` added 66 comparisons and no additional hits. R44 (`7dcc8ed`) resolved two clock-dependent factory calls and the remaining TypeScript import issue on four targeted refactors. R45 (`d1205d7`) verified 5/6 Python hits by default. R46 added four more exercised targets through Python context managers.

[Linux CI](https://github.com/liorheber/ci-kit/actions/runs/52136757772) verified sandboxed comparison and replay on synthetic Python, JavaScript, TypeScript and Go changes, including a result found by combining two suggestions and an ordered Go channel. Use the [shadow runner](../scripts/prove-shadow/README.md) to measure initial comparisons and time through replay on a separately labeled cohort.

## R41 development checks

**Keep Prove advisory.** One Linux arm64 build (`a1dbf2d`) ran on previously studied projects in disposable offline VMs. The [final check](#final-check) is pending. The runs measure replay on known cases. No new model requests were made. [Linux CI](https://github.com/liorheber/ci-kit/actions/runs/52130392797) also verified isolated comparison and replay on synthetic commits in Python, JavaScript, TypeScript and Go.

| Real fixes | Default | With archived proposals | Default calls | Combined calls |
| --- | ---: | ---: | ---: | ---: |
| Python | 4/6 | 6/6 | 278 | 302 |
| JavaScript | 3/5 | 5/5 | 419 | 456 |
| Go | 3/3 | 3/3 | 575 | 595 |
| Total | 10/14 | 14/14 | 1,272 | 1,353 |

Each hit required an independent assertion and a fresh pinned replay. Default inputs exposed three additional bugs since R31–35. Go now generates inputs from regular expressions and token boundaries. JavaScript combines option values with mixed tokens, line endings and decimal boundaries. The assisted run reused the same 92 suggestions. Prove compared 86. Six raised on the base. These results cannot establish fresh input selection quality or detection on real TypeScript or Java fixes.

### How often the check finished

| Setup | Unchanged | Partial | Inconclusive | Excluded | Targets exercised | Calls compared |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| R31–35 | 47 | 14 | 33 | 6 | 352/486 | 14,666 |
| R41 | 54 | 13 | 27 | 6 | 377/486 | 15,295 |
| R41 with additional dependencies | 60 | 17 | 17 | 6 | 407/496 | 15,907 |

No reports on the 77 controls that reached comparison with staged dependencies. Counting partial, inconclusive and excluded cases leaves **40 unresolved against a limit of five**. Only 60 controls finished unchanged. The two setup rows describe the same 100 controls.

- The ordinary run kept reviewed project import settings. The staged run replaced 14 results with runs using separately pinned dependencies. Ten additional projects reached comparison. Six finished unchanged. Some projects specified ranges, so their original environments may have differed. See [offline staging](../scripts/prove-runtime/README.md#projects-without-a-complete-lock).
- The 17 inconclusive results included five missing dependencies, four cases with no accepted base input, two syntax failures, two discovery misses, two execution failures, one timeout and one unsupported case. Unsupported calls or results were the main blocker in nine partial runs.
- Across all 100 controls the upper median wall time was 8.899 seconds ordinary and 3.494 seconds staged. Each unresolved case was charged 120 seconds. Observed p95 across the 94 attempts was 17.362 and 25.800 seconds respectively. Wall time includes waiting for a shared guest. This sample cannot establish latency on typical PRs.

The wider sample includes the 20 paired controls. All finished unchanged both with and without prior suggestions. Both runs exercised all 142 targets. Prove compared 106 of 128 suggestions across 19 supplied archives. One control had no suggestions. Total comparisons rose from 5,917 to 6,020 after deduplication. Including historical selection time, the assisted median was 7.409 seconds and p95 was 10.133 seconds.

The [Testora results](#testora-with-configured-objects) below are from earlier builds. The original driver and archived inputs were unavailable for an R41 rerun.

The [pilot runner](../scripts/prove-shadow/README.md#repeat-with-archived-proposals) accepts selection time for each PR, including abstentions. Use a separately labeled cohort before enabling a merge gate.

## R31–35 development checks

**The production targets remain unverified.** Evaluators reused 14 known fixes and 100 development controls. These projects informed implementation. There were no fresh provider calls or real TypeScript or Java fixes. Each hit required a pinned replay and an independent assertion.

| Language | Default | Default with archived `--proposals` | Fixes exposed directly by proposals | Proposed calls compared |
| --- | ---: | ---: | ---: | ---: |
| Python | 4/6 | 6/6 | 4/6 | 27/33 |
| JavaScript | 2/5 | 5/5 | 5/5 | 37/37 |
| Go | 1/3 | 3/3 | 3/3 | 22/22 |
| Total | 7/14 | 14/14 | 12/14 | 86/92 |

Default runs used Go R31 (`11e6674`), Python R32 (`c716f78`) and JavaScript R35 (`815bf69`). Proposal runs used R34 (`52c92e2`) for Python and Go and R35 for JavaScript. The combined runs used the same plain JSONL policy in every language. Six Python suggestions raised on the base. The other 86 ran. A direct hit can overlap a default hit. With historical selection time added, the upper median was 12.199 seconds and the maximum was 23.781 seconds. This excludes human review and independent verification. Fresh selection quality and latency remain unknown.

### Refactors

All 20 paired controls finished unchanged in both runs. Both exercised 142/142 targets. Nineteen had 128 archived suggestions and one ran with no suggestions. Prove compared 106 suggestions, bringing the total from 5,835 to 5,938 after deduplication. Including historical selection, the median was 7.805 seconds and p95 was 17.921 seconds.

- On one Python refactor, four exception differences replayed when the evaluator used `--chosen`. Five of the six inputs already threw on the base. With `--proposals`, only the remaining input ran through comparison. Use `--include-rejected` when changes to error behavior matter.
- Paired V8 seeds cleared an earlier random sampling alert on exact replay. Following reordered callback arguments through a JavaScript factory covered two additional exports. That control now exercises 90/90 targets.
- On two other TypeScript controls, Node 24 could transform the syntax. One still needed a custom constructor and the other a missing export. Both remained inconclusive.

### Wider coverage

The wider sample includes the paired controls. **47 finished unchanged, 14 were partial, 33 were inconclusive and six were excluded.** No changes were reported among the 61 that reached comparison. Counting all unresolved cases leaves 53/100 against a maximum of five. Across 94 attempts, the observed VM median was 2.665 seconds and p95 was 17.290 seconds. Charging incomplete runs the full budget puts the median at 120 seconds. Fast failures cannot establish the timing goal.

| Development run | Targets exercised | Calls compared | Unchanged controls |
| --- | ---: | ---: | ---: |
| R29 | 273/443 | 7,994 | 38/100 |
| R31, R32 and R35 | 352/486 | 14,666 | 47/100 |

The 33 inconclusive cases included 19 missing dependencies (11 JavaScript, five Go and three Python), five unsupported inputs or results, three base rejections, two loader failures, two discovery misses, one execution failure and one timeout. Of 16 previously blocked projects with reviewed import settings or staged modules, 13 now reached comparison and eight finished unchanged. These results include that setup.

Use the [shadow runner](../scripts/prove-shadow/README.md) to repeat a cohort with and without archived suggestions. The runner verifies replay inputs, outcomes, image IDs and import settings. Measure input selection and setup separately.

## R30 Python recheck

Build `f588744` pairs Python’s default random generator across revisions and requires differences to reproduce under two additional seeds. It also records public property reads after method calls with `--sequence` and recognizes simple getters with docstrings.

The sole R29 alert on the wider refactors now replayed unchanged with one comparison and no skips. That project retained both targets and went from 60 comparisons to 67. **All 27 wider Python refactors were rerun.** Nineteen finished unchanged, one was partial and seven were inconclusive. The runner made 711 comparisons and exercised 29/58 targets. No differences were reported. The JavaScript and Go results below are from R29.

The 12 paired Python controls all finished unchanged offline. With 11 exact cached requests, 11 finished unchanged and one was partial with no eligible target. Both modes exercised 19/19 targets with zero reports. The six Python fixes repeated at 4/6 offline and 6/6 with prior selections. Five requests matched exactly and one case needed no extra input. All ten witnesses passed independent checks and pinned replays.

The [pilot runner](../scripts/prove-shadow/README.md) now checks both image IDs and reports the combined share of noisy and unresolved controls. It also reports time with incomplete runs charged the full budget. [Linux CI](https://github.com/liorheber/ci-kit/actions/runs/52121405061) verified the runner with pinned Docker images.

## R29 development results

Build `a4ba1c7` ran on 14 previously studied fixes in isolated Linux VMs. Each hit required an independent check and a pinned replay. No new model requests were sent.

| Language | Offline | With previously selected inputs | Source of extra inputs |
| --- | ---: | ---: | --- |
| Python | 4/6 | 6/6 | Five exact cached requests, one case with no eligible target |
| JavaScript | 2/5 | 5/5 | Two exact cached requests, three prior proposals via `--chosen` |
| Go | 1/3 | 3/3 | Three exact cached requests |
| Total | 7/14 | 14/14 | Mixed input sources |

Offline JavaScript detection rose from 1/5 to 2/5. On three fixes, request counters changed even though source excerpts and target names matched. The evaluator supplied earlier proposals explicitly for those three. The combined 14/14 measures reproducibility with known inputs. It cannot estimate fresh selection quality. There were no real TypeScript or Java fixes. The slowest two-pass comparison took 71.241 seconds on a shared host, including historical selection time and excluding queues, human review and independent verification.

### Controls and project setup

On 20 previously studied controls the default run finished all 20 unchanged. With cached inputs, 19 finished unchanged and one had no eligible model target. Both modes exercised 108/108 targets with zero reports. The 19 exact cached requests added 109 comparisons, from 4,691 to 4,800. Including queueing and historical selection time, the assisted median was 13.398 seconds and p95 was 19.231 seconds.

Across the wider 100 controls, **38 finished unchanged, 21 were partial, 34 were inconclusive, six were excluded and one produced a report**. The reported difference involved random sampling and failed a fresh replay. Counting it and all unresolved cases leaves 62/100 against the conservative gate. Only 60 controls reached comparison. The observed median across 94 attempted runs was 2.779 seconds including queues. Charging incomplete runs two minutes puts the median at the full budget.

- R29 made 7,994 comparisons and exercised 273/443 targets. On the same build, staging reviewed modules or setting the import layout let eight more Go projects compare 367 calls. All eight remained partial.
- Missing dependencies blocked five Go, 11 JavaScript and three Python projects. Unsupported inputs or results appeared in 17 partial runs and six inconclusive runs. Skip reasons can overlap.
- The wider sample includes the smaller control set. The quality of its labels varies. These counts describe execution coverage and outstanding work.

[Linux CI](https://github.com/liorheber/ci-kit/actions/runs/52120464581) checked an unchanged edit and replayed two synthetic differences, including one caused by switching between pinned Docker images.

## R28 fixture recheck

Build `516bf62` fixed fixture lifetime, invalid HTTP requests during setup, response key order, SQLite snapshot order and numeric fidelity in the shadow verifier. The Python evaluator repeated the same six development fixes. Offline exposed 4/6. Cached assistance exposed 6/6. All ten pinned replays matched independent checks. The same 12 paired Python controls produced no reports. Offline finished 12 unchanged on 531 comparisons. Cached assistance finished 11 unchanged and one partial on 585 comparisons. The full multi-language results below use R27.

## R27 development results

The frozen build at `b734202` repeated the 14 fixes and 20 paired refactors below in isolated Linux VMs. These projects informed development. The [final check](#final-check) remains open.

| Arm | Fixes exposed | Controls reporting changes | Unresolved controls |
| --- | ---: | ---: | ---: |
| Offline | 6/14 | 0/20 | 0/20 |
| One cached Claude CLI round | 14/14 | 0/20 | 1/20 |

Offline hits were 4/6 Python, 1/5 JavaScript and 1/3 Go. The assisted run exposed all 14 with pinned replays and independent checks. Thirteen requests matched previously approved requests byte for byte. One case had no eligible target. The upper median was 12.705 seconds and the maximum was 38.390 seconds, including the original selection costs. These times exclude manual review, queues and independent verification. This sample contains no real TypeScript or Java fixes. It measures repeatability with cached proposals. It does not measure a fresh model or Jev’s ranking precision.

Both control arms exercised 108/108 targets. Offline made 4,691 comparisons. The assisted run made 4,800 and had one partial result with no eligible model target. All 19 eligible selections came from approved cached requests. The control p50/p95 times were 1.85/3.18 seconds offline and 10.13/14.12 seconds assisted, including queueing. The assisted maximum was 38.505 seconds.

On the 12 Python controls, `--explore` added 26 comparisons and reached one more edited line on each side. All 12 remained unchanged. On the six Python fixes, the flag added no calls and left offline detection at 4/6. The [shadow runner](../scripts/prove-shadow/README.md) checks deployment and replay on a separate cohort. [Linux CI](https://github.com/liorheber/ci-kit/actions/runs/52117820615) verified a Docker replay and one equivalent edit using synthetic inputs.

### Wider refactor sample

R26 reran 94 of the previous 100 controls offline. Six screening exclusions remain unresolved. There were 36 unchanged, 12 partial and 46 inconclusive runs. No differences were reported on the 48 controls with comparisons. Missing modules blocked 35. The runner compared 6,894 calls and exercised 197/440 targets. Only 30 of the 94 controls passed independent checks on both revisions. These labels are insufficient for a production noise estimate. Treating partial and excluded controls as unresolved leaves **64/100 unresolved**.

R27 repeated those 94 runs with previously reviewed import settings on five Go and three JavaScript projects. All eight cleared the missing-module error. Four reached comparison. The other 86 kept their previous status. These options were selected from prior evidence, so the results measure assisted project setup.

| R27 outcomes | Count |
| --- | ---: |
| Unchanged | 38 |
| Partial | 14 |
| Inconclusive | 42 |
| Excluded | 6 |

None of the 52 controls with comparisons reported a change. The runner exercised 219/443 targets and made 7,476 comparisons. Missing modules still blocked 27 controls. Of 30 independently confirmed refactors, 28 were unchanged, one partial and one inconclusive. The overall conservative count is **62/100 unresolved**. On the 52 comparable controls, VM wall time was 2.58 seconds at the median, 20.10 seconds at p95 and 43.85 seconds maximum. Quick setup failures cannot establish typical production latency.

## R26 development results

These projects informed development. They cannot establish detection, noise or latency on unseen PRs. See the [final check](#final-check) for the required sample.

### Reversed bug fixes

| Language | Offline | One Claude CLI round |
| --- | ---: | ---: |
| Python | 4/6 | 6/6 |
| JavaScript | 1/5 | 5/5 |
| Go | 1/3 | 3/3 |
| Total | 6/14 | 14/14 |

Each hit required a pinned replay and an independent check of the same behavior. No real TypeScript fixes were included. Two Python excerpts contained worked examples. All 13 eligible requests matched approved requests byte for byte. One case had no eligible target. This measures repeatability with cached answers. Fresh selections may differ.

The assisted upper median was 13.47 seconds and the maximum was 43.35 seconds. These measurements include both guest runs and the original selection cost. They exclude queueing, manual review and independent verification.

### Harmless changes

| Mode | Comparisons | Reports | Unchanged | Partial | Median | p95 | Maximum |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| Offline | 4,691 | 0 | 20 | 0 | 3.30 s | 8.23 s | 12.26 s |
| One Claude CLI round | 4,800 | 0 | 19 | 1 | 11.94 s | 17.50 s | 37.50 s |

Both modes exercised all 108 targets across 20 refactors. One control lacked an eligible model target. Counting it as unresolved puts this sample at the limit of one in twenty. One JavaScript project had 92 unsupported generated calls despite having comparisons on every target. The base rejected 2,174 offline calls and 2,196 assisted calls.

All 19 eligible requests matched previously approved requests byte for byte. Of 128 proposals, 125 were accepted and three were duplicates. The CLI added six local setup variants. Together these attempts yielded 109 comparisons on 26 of 36 eligible targets. Times include VM queueing and the original selection times. Manual review is excluded. The final scorer charges unresolved runs the full budget.

## Automatic input selection

The [model-input trial](../scripts/prove-ai-trial/README.md) uses five invented bugs and five matched equivalent edits. The default CLI caught 1/5 bugs. In the first working Claude CLI run, all five bugs replayed but the model declined to suggest calls for **every control**. All five control runs were inconclusive. We changed the instructions to request examples reaching the edited code even when both sides look equivalent. With R16 and up to two rounds the same ten comparisons produced five exact hits and five clean controls with model calls. The median was 5.349 seconds and the maximum was 9.087 seconds including selection and confirmation. This is a development regression test. It was designed to stress known gaps and reused during tuning. The separate offline suite reproduced 12/12 synthetic bugs with 23 clean controls and one uncovered control.

### R16 on 14 public historical fixes

Independent evaluators repeated the earlier open development comparison with one automated Claude CLI round. Each selected witness had to match the independently checked bug and reproduce with the pinned command. We counted fixes once. Four ineligible cases remain in the denominator.

| Language | Offline hits | With selection | Requests completed | Model proposals compared | AI-sourced differences |
| --- | ---: | ---: | ---: | ---: | ---: |
| Python | 3/6 | 5/6 | 3/6 | 19/21 | 14 |
| JavaScript | 1/5 | 5/5 | 5/5 | 37/37 | 30 |
| Go | 1/3 | 2/3 | 2/3 | 14/14 | 11 |
| Total | 5/14 | 12/14 | 10/14 | 70/72 | 55 |

The assisted result was 85.7%. An additional Go change replayed but failed the specific check and did not count. One Python request included a public docstring with a relevant example. These fixes were reused, had no TypeScript cases, and are excluded from the final evaluation. Earlier independently chosen JSONL inputs yielded 13/14 on R14. That result used a different input policy.

Each comparison ran in isolated Linux guests without credentials or network access. The first guest captured the bounded request. A reviewer checked for public production content, then an external helper called the same Claude CLI transport. A fresh guest required an identical request before consuming its answer. Default guest time totaled 10.15 seconds for Python, 8.46 for JavaScript and 39.68 for Go. Two assisted passes including selection totaled 50.76, 63.87 and 109.33 seconds respectively. These are totals per language. They exclude manual review, queuing, independent verification and extra prompt checks. They do not establish end-to-end throughput on typical PRs. API transports for Ergo via AI Gateway, OpenAI and Anthropic were checked against fake responses only.

### R17 and R18 retests

R17 added enclosing class names and Go consumer signatures. Retesting the four R16 cases with no eligible requests found no additional hits. The Go model exercised state setters. The actual readers used a separate cache. R18 linked writes to package variables with their readers, and adjusted the filters for generated headers and computed key bindings.

On all 14 cases, R18 reproduced **5/14 offline and 13/14 assisted**. The latter is 92.9% on this reused sample. The five JavaScript cases, three Go cases and five of six Python cases each had an independently confirmed replay. Three Python, five JavaScript and two Go requests exactly matched prior approved requests and reused their answers. Timings include the original selection cost. Two public Python docstrings or comments included worked examples. One Python request had only baseline rejections and one case still had no eligible request.

| R18 | Offline comparisons | Assisted comparisons | Model comparisons | Assisted time across cases |
| --- | ---: | ---: | ---: | ---: |
| Python | 255 | 279 | 24 | 50.964 s |
| JavaScript | 375 | 412 | 37 | 50.378 s |
| Go | 541 | 563 | 22 | 100.464 s |

The control check reused the first ten previously exercised refactors in the supplemental set whose independent tests passed on both sides. These controls were selected for comparability and exclude unexercised projects. The offline run returned nine unchanged and one partial result. R16 had no eligible model requests and ten partial results. R18 added model calls on four PRs, yielding three unchanged and seven partial overall. Neither version reported a change. A conservative gate charges all seven unresolved cases. R19 reduced eligibility to two and was stopped before new provider calls.

### R20 on the same 14 fixes

The frozen R20 executable repeated the R18 result. Offline exposed 5/14, and one model round plus the offline inputs exposed **13/14**. The 13 hits passed independent checks and pinned replays. Thirteen requests matched previous request bytes exactly, so the evaluators reused the approved replies and charged their original selection times. One Python case had no eligible target. This measures repeatability with those selections. It cannot establish how often a fresh provider run would choose equivalent inputs.

The assisted times in seconds included both guest startups and the original selection cost. Sorted values were 3.327, 6.688, 6.932, 7.276, 8.577, 8.844, 9.467, 10.206, 10.615, 12.700, 13.291, 22.504, 24.314 and 25.194. The upper median was 10.206 seconds. These measurements exclude packaging, queueing, manual disclosure review, replay and independent verification. They do not apply the final scorer’s full-budget penalty to unresolved cases.

### R20 control design

R20 discards computed key assignments one line at a time when the expression is self-contained. Ambiguous continuations, literal credentials and strong markers still block the file. These filters cannot establish that a file is safe to share.

The same first ten controls now had nine eligible requests, four of which matched earlier requests exactly. All nine produced usable model comparisons. The CLI compared 49 of 61 proposed calls and 3,831 calls overall. Seven PRs were unchanged. Three remained partial because of a sensitive file, unsupported inputs and a pre-existing timeout. None reported differences. Median time was 7.935 seconds and maximum time was 66.929 seconds, including both guest runs and model selection. One production docstring included a worked example. We froze R20 before checking the other ten refactors in the supplemental cohort.

The other ten yielded zero reports, seven unchanged, two partial and one inconclusive with automatic selection. Across all twenty the comparison covered 93/108 targets in either arm. Eighteen model requests were eligible and byte-matched. Fourteen were fresh. Seventeen PRs had model comparisons. Of 119 proposals, three duplicated earlier calls, 15 were rejected by the base and eight were unsupported. The 93 usable calls exercised 24 of 35 eligible targets.

| R20 on 20 refactors | Total pairs | Reported | Unchanged | Partial | Inconclusive | Median | p95 | Maximum |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| Offline | 4,240 | 0 | 17 | 2 | 1 | 1.44 s | 3.71 s | 31.59 s |
| Automatic selection | 4,333 | 0 | 14 | 5 | 1 | 7.76 s | 10.47 s | 66.93 s |

These are measured nearest-rank timings including the original cost of any reused selections. The final evaluator charges unresolved cases the full budget. **Six unresolved controls out of twenty exceed the conservative allowance of one.** The absence of observed reports on this sample does not establish a 5% noise bound. These twenty are a subset of the earlier 100, and the first ten informed development.

### R21 receiver and timeout checks

The same 14 development fixes yielded 5 offline hits and 13 assisted hits. Twelve approved requests matched cached responses byte for byte. One request was fresh and one case lacked an eligible target. The upper median assisted time was 11.470 seconds and the maximum was 34.175 seconds.

On the same 20 controls, R21 exercised 98/108 targets and reported no changes. Offline, 17 were unchanged and three partial. With selection, 16 were unchanged and four partial. The model added 103 comparisons across 18 controls. One control had no eligible target and one rejected every model input on the base. The assisted median was 8.93 seconds and the maximum was 52.154 seconds.

### R23 on the same 14 fixes

R23 exposed **6/14 offline and 14/14 with selection**. Each hit matched an independent check and a pinned replay. The Python adapter combined valid string formats with receiver setup. This exposed the sixth Python fix in both arms. The other cases were five JavaScript fixes and three Go fixes. The sample contained no TypeScript fixes.

Twelve eligible requests matched cached responses exactly, one received a fresh answer and one case had no eligible target. The upper median assisted time was 21.162 seconds and the maximum was 58.038 seconds, including original selection cost and both guest runs. These times exclude queue delays, manual review and independent checks. The projects informed development and remain excluded from final evaluation.

### R23 on the same 20 controls

| Mode | Comparisons | Reported | Unchanged | Partial | Median | p95 | Maximum |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| Offline | 4,639 | 0 | 17 | 3 | 4.62 s | 25.31 s | 44.56 s |
| Automatic selection | 4,748 | 0 | 16 | 4 | 11.73 s | 23.54 s | 99.90 s |

Both modes exercised 103/108 targets. JavaScript timeouts fell to zero. A Go method, four JavaScript targets and asymmetric Python iterator results left three PRs partial. The fourth lacked an eligible model target. **Four unresolved controls exceed the allowance of one.** The evaluation charges unresolved runs the full budget.

Eighteen model requests matched approved cached requests. One was fresh. The model proposed 128 calls. Prove accepted 125, skipped three duplicates and tried six additional calls with locally inferred setup. Of these 131 attempts, 109 contributed comparisons across 19 PRs and 22 threw on the base.

The table includes VM queueing and, for assisted runs, both guests and original selection time. It excludes manual review. Shared runner contention varied across runs.

### R24 and R25 coverage checks

R24 generated rows matching Python tuple unpacking, supplied Go structs to reflection and exercised JavaScript callback factories. On the same 20 controls, R24 covered 106/108 targets. Offline, 19 were unchanged and one partial. With model input selection, 18 were unchanged and two partial. Neither mode reported a change.

The two remaining JavaScript targets passed callbacks through a helper. R25 looked for exactly two arguments to that helper. The same control remained partial. R26 accepts extra arguments after the method and receiver. These retests informed the implementation.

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

The [synthetic harness](../scripts/prove-trial/README.md) reproduced all 12 expected witnesses on R30, R41, R47, R51 and the subsequent CLI builds `41e1ebb` and `dc482c3`. All 24 controls finished clean, up from 23 on R29. These examples check implementation behavior and carry no weight in the real-project score.

## Verification references

| Development record | SHA-256 |
| --- | --- |
| R59 staged | `77f89e57147340180501fa93e15490a53477897f1c2d1ff6b8b6645254519714` |
| R62 Python aggregate | `756620d101171c6171a6ef61bb20c5fc7c3248010cbe37ec449d7b77c4d2fbe8` |
| R62 JavaScript aggregate | `6ba2cc9089b9e759090e47be520efeec9d5a7323cdddcde394d20deb38cea6e5` |
| R62 Go receipt | `4498465709c8ca17af8124a6345d8993b4cf98cec5f1b8ae28d5b225dec2bbf0` |
| R62 staged | `4b7a332ce7382215f99c72a3e0757fb3015a3f142f0f6c626fdb52940a011692` |
| R62 aggregate | `f02dc7d0ae2c43946ecfdbd64a54435fa0080cc9aa1ab8906e868c20871d2168` |
| R62 extra dependency trial | `6afcce20aae3a0d74f42476c8a99adb8f7af0124073413d15fb1ea2cc6778f54` |

R10 corresponds to `a106e95`, R13 to `b3fd824`, R14 to `21d6f06`, R15 to `aab1d06`, R16 to `62859c8`, R17 to `2e4beb9`, R18 to `c543ed4`, R20 to `4b96cfd`, R21 to `6285ece`, R23 to `f20b514`, R24 to `5da038f`, R25 to `4e14d85` and R26 to `1ce7fc3`. These SHA-256 digests identify the frozen evaluation records. Selection manifests and per-case reports stay in independent custody.

| Record | SHA-256 |
| --- | --- |
| Linux arm64 R57 | `381430514ecbdddc4be20eaff05ec347e18177f141451d2826d56801528832c7` |
| Linux arm64 R55 | `a68caffe620569b967c79b8bc2bad45da2fff196cb9c1635956aee44c5558813` |
| Linux arm64 R54 | `fcd7aa50029611731a000a76b938feaa6f67750b92dcb0f5c4483992ff5d1225` |
| JavaScript fixes and gates R54 | `67166981d95317e3c7902233b7940ff96d604a06f7637ef35e5cdaebe3b28886` |
| Python fixes R55 | `5e3250a5418659af5eb2d760480b877d3ce816cd1e8625c8c453e93a7fd5276a` |
| Python gates R55 | `e7fd8434ee8e69b0794b13271496ac49d5c40b706116333264089fbe795632bd` |
| Go fixes and gates R55 | `ad84dc6529bb8fe277d768d83022a90b3bb1704d5199ce024eec3dc20c06ea9f` |
| Wider controls R54 | `cb230cb5005b884e873bedd3c7f515a1a415289356e6c5cf01029a1170267425` |
| JavaScript exploration R54 | `058c062061e8f42e3706b474c16d7df76047b5cba554909e27c429361498290b` |
| JavaScript exploration replay R54 | `c90b77308f899f2eadb1008a9682cb6f966fa9fce0a550099201722ece45695c` |
| Workload checks R51 | `de0d7bf34744a9bfe0836cfb34623bf32249bc05097ef330d71b00e55585972b` |
| Synthetic Claude CLI run R57 | `edd1a4d58ec054fbabe9fe0feb2cb836aa461f771bfd5a261b31993e79ab4476` |
| Go fixes R57 | `064ebac7f70b7bdd40d5da464d5ae593023196bdb3a1d1bf9a8c08176acd424a` |
| Wider controls R57 | `3c83ecdeb950eb47ea7e94f061ae5a04b54cbb977022073abccb4d6cb58d87ce` |
| Ordinary R57 | `1657483cc6f54dc1da1aec51f20ea92f8bf00ab9f01b8fca58bd70e929fc7f0f` |
| Staged R57 | `fdbc9b7038bf0c81e51a751725ea227bf939d7fbba0ddeffc6c90b9d3eed6490` |
| Additional runtime checks R57 | `dec254d67be0c962de17d653a0f68b32b6e59d8ed286503a1885d012660decbf` |
| Paired default R57 | `52e0614a12cbc43e788029b28b28c63ab07dbb9eb3695e2e86deeaf5351b61d5` |
| Paired proposals R57 | `44079e174cd54610dbc6dc8813c11ea4656207112a68d25dccbb822f64489333` |
| Submitted subset R57 | `94c31f33946d015152a93f5d11dc3c7e7bef1f2c0a7d849b9bfc7dff62f6df41` |
| Linux arm64 R51 | `366ac21fbe1e771a0ac5eb73a468135a679b5752aeee3de7ad68ae5282774b2f` |
| Go controls R51 | `53b4fd56491b680bb6fed825bd7f4d6c51993c4308315be79f6e985dffc7436a` |
| Targeted Go checks R51 | `014f04a1717293594c22b57ada08e0cba9193d68eb1cd433cddb31433eccbf75` |
| Go fixes R51 | `f4b6ee286184e60b80a89cee7ae8761391b29733f10626e3b937f1b40846baab` |
| Python fixes R51 | `7f74da882ce51e333b32ee884fb327dea4defb6288b9a6cb2c3bc4c270d020e6` |
| Wider controls R51 | `4892148ef47d0b683ca1aba80a1fc46afdd78a02462466cf00ee70a771fd46ca` |
| Ordinary R51 | `b1ee9e2e6a72d341025d9c6902bfd076f47f9f3c97e00b19d0d273e957aca243` |
| Staged R51 | `f53897d3aea29183eb33bca4ee9e432c321c0a9c1a56839b9c0d5a60dd4199b7` |
| Additional runtime checks R51 | `8b47570318e4671a93589b4318e74dafc1944249b5ac7e7d1b5039f86aa0f062` |
| Paired default R51 | `d0f8608556fbef74e49edb9dcd5a7fdc33a3d15a6ef4b2e2772da8a8bc827155` |
| Paired proposals R51 | `cb431da3b44765ea20693b4046a46b02caba8ec09d96c525d843a247d47d5580` |
| Submitted subset R51 | `0ca4dc871236ded1b9db73d594e37ba79ff7bbe701538e46644d641fe6fb7baa` |
| JavaScript fixes R51 | `7e601f9064c5b16b9f31e8cfbe33faa5da866056910acb4cdf70222045ba95de` |
| Linux arm64 R48 | `21125b668d25c7defd31a5dbd86bf7a20b8519b18e67677050dedb7eb45a61b7` |
| Go fixes R48 | `05a16dbd6608d71d8457b235a760368a0976a1d5b128add57acb5cd0275e0659` |
| Go controls R48 | `f16a32637c018311699340a75456a42c654a8b3baa788b1f7e1d53e31e80fc33` |
| Linux arm64 R49 | `2891b8a879810f1354f6d43c6a3239d4efb4ff0e48fb98f6aaec61a0789337df` |
| Targeted Go controls R49 | `d252ce5f50fdabd88c4691b8f519e051be21ad7eb2b7598c4bc331d9891a79cd` |
| Linux arm64 R50 | `c39632ed5946ee24bdf57265ab826378c62a71e6c048f6e5f62cf9610d1f1c47` |
| Python controls R50 | `53903d1412da6fe9742e6bf735550686798865641bbb321a649cd6cad8804643` |
| Python fixes R50 | `df68193e3f4f2f24452a4c415aca78b7a5413ed660e2b8d64d2f4abf621ff266` |
| Linux arm64 R47 | `16e81d5314ea30ec1f6522d49b138d2e7bf8c06ad88e494cce0e526bcd99b682` |
| Python fixes R47 | `02507f7727a21d352af7403bbf0596052fa88807a758fc78a8dd0e5d135aa991` |
| JavaScript fixes R47 | `3df1711cf164f49fd66ef178c6a4c5b4700919a65a42090fdf8fce13b30b845e` |
| Go fixes R47 | `c978de0bb599c445c452e821e6bdf64387ab2eada2d728789350cb9634ea6890` |
| Wider controls R47 | `c00b7cb65887c3f3b03f11a5802768864412bed0e435d365bccca9924ca3bc7d` |
| Ordinary R47 | `f0e8a295df87455d88a956d152c71001daccd33bdb6bf3e080902b9ecc22f4e7` |
| Staged R47 | `1f34d7a4698872b5ecc77838ffae672fb438caa13e48b73c3fc5e3676d19a179` |
| Additional runtime checks R47 | `63ce5a15863eccf32a20298b2e3657e32fafc2dd2671d4ae7574bf4b6c58d427` |
| Paired default R47 | `639882182226930847d813dea00673a08d0b3f1cbc1c461f57a434ed6161d23d` |
| Paired proposals R47 | `e94722386bcd7a8c408147e2327b7389eeb7ae7655285677dc4c1eaaff6e67c3` |
| Targeted checks R47 | `4f3fb01667492f3d7a47c9d299a252f48ea9ac86f380d31c0e302e2392175456` |
| Linux arm64 R46 | `7787bd12380201b6826d2e9e4296e21a0282fb82a4c4fa27e4d2dda21d53ba58` |
| JavaScript fixes R46 | `dfd6e9abe89175f282e248e3aeadf96437dc268d4c530de467a787ed3acc7435` |
| Python fixes R46 | `3d89d86ca623dc0f48c561526671f904bbcc11a14df42b5c672d4fde9fd44379` |
| Go fixes R46 | `2d825f2eadcc6b73de021762ff2df93ba8896caec5c4f1faa2b8a6e244c6bd68` |
| Wider controls R46 | `6dca3a16d5a6388c5193d2888f096fe03488874055c4f2b2e1b94e4889cda53b` |
| Ordinary R46 | `30be2eac624f4467eeb8d057046f04cfff0d195d0914c719d9005e89ee69fcc8` |
| Staged R46 | `fcc4d543e9219d5b8b7b0e76d1217ef33ec000f581c64c97bf5debc0b6528ef8` |
| Additional runtime checks R46 | `f8f9bee84eccfe5c881b5ba7f0462ff5570faa5230da095d0998316b1e708928` |
| Paired default R46 | `bdad2bb37741ad4227a1a2c4c3d0e904befe2db1cc4f630bf0354a4b772b9875` |
| Paired proposals R46 | `d66b67390527d3bc6a0438c2041b6a8dc7c8362571b7c252c8586c2c52af1a1b` |
| Linux arm64 R43 | `fd93658258bf826e2c27525bd0e474c27aaddac3fba47fed1746f82844f27101` |
| JavaScript fixes R43 | `7ce0656ae708c4e71a49d0e7fa0465588a7d950aa682727352342b2ddf9de791` |
| Python fixes R43 | `b4bda93190ed1d841d42af00ac4a776fe4b47c6140ed04384a685eba7a430c18` |
| Python exploration R43 | `824657e1fbc04b7212b70f8463a78d20567e55a16ea9b0ff8069e96709f99ed6` |
| Go fixes R43 | `319303a25120b30b91ae79debd4fd96b6846eb99d86146ca217822d289953523` |
| Go exploration R43 | `0e6ba81cf0348c613b1d12b5644c778f2f1ebfb5f5f5294174d60e2985952aed` |
| Wider controls R43 | `c9c31b24886c96e7afa6fa16833a2dc58d0347d4f44f526efd187fdbeb0f0f8a` |
| Ordinary R43 | `3907041a6bfc4ae6e8ff3f30c575ae41345319d4d0c61059eb4ba6ca22a6a287` |
| Staged R43 | `79a0dd0545878fd42d35a44218bd9c0f1d29aeff23f90b3c24a2fddd5769e0a3` |
| Additional runtime checks R43 | `12374de79502b2c1b57484842eb21b6d17b96aa4728b5ad68530c5715a7d97a1` |
| Paired default R43 | `9a26c674122f8c7d6516019886930f8ddf1765766f2aa2b7ef0342d46e663e7d` |
| Paired proposals R43 | `ebc7f9bf66aef48eb26d3f9d554de350c68303c713278af8146ad057610e46e1` |
| Linux arm64 R44 | `a7a951d348db8530da27620404be899992071f98d8ddd1549356a352c3f6285c` |
| Targeted JS and TS refactors R44 | `394b8ba322abe92421b66c7dff79cf51276c60ced0f749ef511ba0abdbc4c82a` |
| Linux arm64 R45 | `32aab5298e561731362fce4b77a3626194359e069a3435b0b7a8fd9cf7de0b9c` |
| Python fixes R45 | `2128b79e47a69ca22d9f46837bfda460bd214585235efb7a5ab4e8b7a3ea56c7` |
| Linux arm64 R41 | `78508dfb6b4d1ddb78b3e0fdc7d4775889a7dc46303519643b340ede8c73cbba` |
| JavaScript fixes R41 | `a1fc524731f18f5ec4575ad6055ff303532443db5d80d388ddb199d797fc77f5` |
| Wider controls R41 | `69dd995f202301a047fe81bdd334142366570b5b067eb6d1e6e2b49982afa4e7` |
| Ordinary R41 | `f6590f85496062f6cd0b8eb889ff2aeab3f18851cb08da51cd10cb285d88ec14` |
| Staged R41 | `26b80074950fa89338c61392cb669570ebfeb1b9050f605b8b123864bf78949b` |
| Additional runtime checks R41 | `6d5b00142a6ff2bc306ec1ef35e6e6e75154545de1a9e1987c45b713e4335305` |
| Paired default R41 | `bfa32d3ebde9390c6ea7f46dbf740a36a478cf9382a5d63b0b683cb0722c36c7` |
| Paired proposals R41 | `c932280fd01abe6a650c3f546dac301ff42b066f1a84e1259e694cad481b3934` |
| Wider controls R37–38 | `e8f5d73c34ed2756db5c8a3a4c79268e98914e34050a22ebb4d87c972007e600` |
| Wider controls R39–40 | `f6503ddc65ef82d6072fb58878aea472b5d35023c18d17d0a4e2e63fc9a3ca3b` |
| Python fixes R41 | `c03fcd4f875dbc83ea488ad2816d92f523cf07f8b140e713e2ed42ae1c4d7394` |
| Go fixes R41 | `8eb11b8e8f6a5698d67360aa0dd393d0135b5a10e36dbca6a05455a1c20dc41e` |
| Wider controls R31, R32, R35 | `94e0e727624351ba28a38550a15cb7f6209a2997f706b50aca4388eeaacbabcd` |
| Paired default R31, R32, R35 | `9cb8ce3b148e47de77d06eba0a7a3563348012038e2ef35d287d704ab2587668` |
| Paired proposals R34–35 | `f35fa966ef3bb1854e674d5764d393076f75848d1aa6687cf1e5621ce214c122` |
| 19 proposal controls R34–35 | `383697d8a533dad4534a007c54c8c6c8b3f312db5259586335191a5b866c0166` |
| JavaScript controls R35 | `fc99387ac3a1c0720ae3eefe3b1706c8a3c90afbb6294a2adc89cd09398b029c` |
| Linux arm64 R35 | `5205549f29f39c21756fc0db549f23f2abd2d3f9b144c48c9215e8591ccba78c` |
| JavaScript fixes R35 | `1760e9a1c528f9239ddf5f27d7ccd9688acf8ee4cfb9ff81ac0b73f2f42d0904` |
| Go proposals R34 | `abf7e815c88b8b84e37b08b2477a4438ecb9e1940dee9e6e1bae0c265a3ab4d3` |
| Python proposals R34 | `bbe78124a5ad86ae642980f8797ebfdb5f9796740352e63055c1cb3b72818b91` |
| JavaScript proposals R34 | `9eb15ce0eb09ac9bf96d5b3d53d5514b2e2421f95a9552a63d382810ae3d0c58` |
| Paired controls R34 | `a9ebd6ca520e7af35e8e75e150ceb5ac20aa8468744e63784851b86def7f3b40` |
| 19 proposal controls R34 | `5380e884f85fa85a9b934d9545b026bcdc602501fe128a6b65be3d0cdcfd299f` |
| Linux arm64 R31 | `d57298f65df21a1a25538aa95d241d43e6143a1f775fa27fd01f9ce88e1b61cc` |
| Linux arm64 R32 | `567159bf94ef659c4295498246281303a95d551a51797f2ff32e3c1500115d18` |
| Linux arm64 R33 | `8d1f453a7803fa9ef9a72b9095f30617b7474dc0035ed91c8d2b9eeeac784325` |
| Linux arm64 R34 | `bf4a4edded3c5a0bf0f31e485cfb1219abd2abc8e824d58302741eace841a433` |
| Go fixes R31 | `e193928f936ee1219419ce5ac3fe18903686207ecde9939e7e443567d6aa1b97` |
| Python fixes R32 | `33368ddf0d24867781cd70f7f56848eb5fe7e3dc478072238178f2f44d63bf23` |
| JavaScript fixes R33 | `02d9ef99866e8a1cd01405ac709f285b694a99bfc1d68ada3f56b42f1690490c` |
| Python controls R32 | `4d225b8f98acf69de591d1b3c1f9ca9ceb3996f95e1e2c1b2aa23130c51839d1` |
| Wider controls R31–33 | `312bd3b33308b1341dc0c9780bddd22789770dd47b66f6ab3490f10b8b898d31` |
| Paired offline R31–33 | `2d95d4e09a2f89c2a133168e6d2435b44d302fac462458d535004421809e45aa` |
| Paired cache R31–33 | `472040cc990e62659d8c04d4f86da05f6aebca6fc2d9c4995b0c0c9d5ef9f955` |
| Extra JavaScript control R33 | `6a4195bd99715814e0e931dd9869cb7b537fd7f9efee7b57efc5634a31f8e6bb` |
| Explicit Python error replays R32 | `39b795c93d225c624ce0b80ebc9f52dc2ee4f2c2c441a431c2790bb9d761f8fd` |
| Node 24 control pair R33 | `a79ac5b83816beade4ad7525dccb0a94d399905071ba704aa101fbebd7fe2195` |
| Linux arm64 R30 | `fb331c62de81751dd39c62efd8ba08c556fb4f95e1ae5929e02d840b6bfce9a3` |
| Python controls R30 | `71b5359a2b37d94480e2353502c7769ed54afaf70ebb7a90b063500713541586` |
| Python fixes R30 | `f7ff3ef4579040fc809df9a8574391b808620a11c08848c083809fa7981984e2` |
| Linux arm64 R29 | `e1c41ed12e483080f1e6619b1123c31b073ab4e7fd913a54c52c492b39e67e2b` |
| Python fixes R29 | `5260c55b1f2de92236240075c3a6fd4e523d7639d6705ed38561b51343eb656c` |
| JavaScript fixes R29 | `cf6d395207097b93ac318c9e911bee4804143cbc1f510851b2be7fad8d69cd77` |
| Go fixes R29 | `21c787ccd6e421f33a9f61aa3184a3e8f367cabef0a12b8e6ac828d0bc46cfad` |
| Paired controls R29 | `79e0935603e6641549a1aa89012141d6c92c66fee2d33e0540423b1688b42c62` |
| Wider refactors R29 | `cdab9e5cb40a849c2a592723310f4e6ef1da7ddca87da8946001482a65de8a89` |
| Paired setup checks R29 | `bc23e5f23bce8462097d016e681e137d0eb7c5d7441cc3de7b9f933ec9d65e7a` |
| Python controls R28 | `1ec4ac8ac0729ed8241515d28c8a0ef09735663c0036cd75acd1f170e8c93fe5` |
| Python fixes R28 | `f53fa748e79738924725a8d22aa2da7fac59dfa692bd015bd3074d75ced99d6e` |
| Linux arm64 R28 | `b9d3d5f136e0739320ca09144fdbbddbc40ed205d1564a2e4608edddebd7f6a5` |
| Linux arm64 R27 | `b3fe41ed09071f61186d9e238781fd44da02e81ed18dfcca82623910bc017b7a` |
| Python fixes R27 | `cb0729ba344c3feab2a07f461ada056509da4d0d0cc610f274c3cc5b110b39c1` |
| JavaScript fixes R27 | `3467b661cd59d7edad1980400589e6ab4bf67fcfe486aa967ba381f5e63dfe70` |
| Go fixes R27 | `0d38284366e6096a73726f1f8c57863ab410a188ff20b0c75e8c630e92c65b13` |
| Supplemental controls R27 | `f08cd6c46c99afffaf9730f794f1b56024fcede3fdd14be09cb59cb668497785` |
| Wider refactors with reviewed import settings R27 | `57087372dbdb728e63ed58ea67c9142f7a699b085e5a1e9e67171bd02c4e95d2` |
| Wider default refactors R26 | `87e64b6ff8bf77732c95de81b95dfa4b6d9b3b65c44618df71996a0856b38625` |
| Linux arm64 R26 | `65fce02624acd3bf5851e3b70b534a848373635c48653c542470d1424aef9e4c` |
| Supplemental controls R26 | `f697cf8072ffe0f880fab2210cfa0082cb95f996db32bb19e4449ad66fb5087a` |
| Linux arm64 R25 | `9cda4d5a9b61bfda4d1f0aa4579df4550eb4ba2b6757c8eee67531d72ebeb317` |
| Supplemental controls R25 | `44e645c3c0a292afb8b1a4e24e8e7da85983c0ccc0d3bbf44975fb515acf400a` |
| Linux arm64 R24 | `782052e4f85bcc87db4358ca514f9fc834eaa1aee6af677d8c55b4ec149d59fd` |
| Supplemental controls R24 | `5366404cf5ea275248368d0b0387830cdf52fcf2a22b7e01aa5c4afb6faba1e7` |
| Linux arm64 R23 | `90998ae90e6e60db5ce04d9dd8c634be9721da834fe48bbf1abe910cf676296e` |
| Supplemental controls R23 | `62d60cf530fde4f029b5253c7129898db39dfd1feea5432acd3e5e827dce97c5` |
| Linux arm64 R21 | `b992a23f7d572f6a3991222648edd4439ca05b638c0fa95406ad6203bc0bf68c` |
| Supplemental controls R21 | `7443574b204ecce932a66e30f4bf6bb76aebec4fa5986e4cfefcf805473d7916` |
| Linux arm64 R20 | `442d779b5efc4ffb80b848dd1f4debd1e3ca627a64b06d2e8bc520304b536013` |
| Supplemental controls R20 | `c54236006ea4185dde63047c09726dff979769f5501e3308048db8c74977ae0f` |
| First ten controls R20 | `44f06526bb1c4bef5a7ecc60740bcb7bd5ccafc24187f79cb9be739e028978f7` |
| Linux arm64 R18 | `4ca7efc7560fcb0c7be84cefaa90779f9d8c937e418706f7939e9b1a9596b2bb` |
| Control aggregate R18 | `d564bd7f0c27d990f55463e50bf43e280159d9436fd4869052889f19fdb1c955` |
| Control aggregate R16 | `b440ab644efa4f52553887b1dcf32b427961d842c757062cee5c257f9505e247` |
| Linux arm64 R17 | `8f098018ccf9d88e20f82123e14eb687fef91df88879aeb073f4fca1fd8cfc88` |
| Linux arm64 R16 | `6afd2ae7e6ca5ffbe83404a31a330ef77a02aeb2f99439678b275d71c95e558a` |
| Host input selector R16 | `97ff0e55044033557fcd1ee398fcd850bd4636a9ac64ac2caf634afdb8de7572` |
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
