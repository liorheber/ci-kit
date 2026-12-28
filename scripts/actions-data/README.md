# Monthly public GitHub Actions sample

Run from the repository root with Python 3.9+ and GitHub CLI authenticated to github.com. The tests run offline against synthetic metadata and the published snapshots.

```sh
python3 -B -m unittest discover -s scripts/actions-data
python3 scripts/actions-data/collect.py 2026-10
python3 scripts/actions-data/collect.py 2026-11
```

Choose a closed UTC month. A successful run replaces only `site/src/research/snapshots/YYYY-MM.json`. Review the diff before publishing. The collection timestamp is UTC. Later retries, deleted runs and GitHub retention can change a new sample for the same month. Keep the original snapshot to reproduce the published calculations.

## Sample

1. Use the fixed 20 public projects in [collect.py](collect.py). They were selected by hand to cover several language ecosystems and active projects. This convenience sample cannot estimate the rate across GitHub.
2. [List workflow runs](https://docs.github.com/en/rest/actions/workflow-runs#list-workflow-runs-for-a-repository) for each project with `event=pull_request`, `status=completed` and `created` from the first through last UTC day of the month. Take the first two pages of 100 runs, most recent first, or all available runs if fewer. This cap favors late-month activity in busy projects. Count one workflow run once, regardless of job or attempt count. One PR may contribute several runs.
3. Count those rows in `sampled`. Keep only final conclusions of `success` or `failure`. For runs with more than one attempt, [request attempt 1](https://docs.github.com/en/rest/actions/workflow-runs#get-a-workflow-run-attempt) and require the same two possible conclusions. Discard other outcomes, including cancellations, skips and timeouts, without backfilling. The latest outcome at collection time is final for this snapshot, even if the retry occurred later. Intermediate attempts do not affect the classification.
4. Sum the eligible counts across repositories before dividing. A zero denominator means the rate is unavailable. Each eligible run carries the same weight. A recovery shows an outcome change and cannot establish flakiness or its cause.

| Count | Meaning among eligible workflow runs |
| --- | --- |
| `runs` | Both first and final attempts qualify |
| `initialFailures` | First attempt failed |
| `finalFailures` | Latest attempt failed |
| `reruns` | More than one attempt, including runs that first succeeded |
| `retriedFailures` | First attempt failed and the run was retried |
| `recovered` | First attempt failed and the latest succeeded |

First-attempt failure rate is `initialFailures / runs`. The share of initial failures retried is `retriedFailures / initialFailures`. Recovery among retried failures is `recovered / retriedFailures`. Using `recovered / initialFailures` instead answers how many original failures ultimately passed across the full sample of failures.

## Data handling

The collector invokes `gh api` with read-only GET requests, projects metadata in memory and writes only aggregate counts and the public repository list. Run IDs are transient lookup keys. It never requests logs, artifacts, source or patches. No project code is executed. Each invocation allows at most 500 API calls, including retries on timeouts and server errors. Failed requests, incomplete pages, mismatched or duplicate runs and an entirely empty sample stop publication and preserve the existing snapshot.

## Refresh and publication

On the 15th at 06:17 UTC, [Monthly Actions data](../../.github/workflows/actions-data.yml) samples the previous month. This gives reruns two weeks to settle. The workflow can also be started manually on main. It skips existing snapshots and existing monthly branches. A read-only job collects, runs the offline tests and builds and tests the site. A separate job with write permission commits one new aggregate JSON file on `data/actions-YYYY-MM`. The job summary links to the comparison. No workflow pushes to main.

A maintainer can open the PR from the comparison link, or enable the local [publisher](publish.py) with a saved GitHub CLI login on a trusted machine. The publisher checks the main workflow and the exact prepared commit, validates the single added file and opens a PR. Subsequent invocations check that same commit and require a clean merge state, the required CI and ci-kit checks and a successful result on every reported check before requesting a squash merge. A closed PR stays closed. Any unexpected data or revision stops automatic publication.

Run `python3 -B publish.py` from an installed copy of this directory. Use a trusted copy outside any branch checkout. Keep `collect.py` alongside it for schema validation. The default targets the previous UTC month from the 15th to month end. Run at least twice to open and then check the PR. For a missed month use `python3 -B publish.py YYYY-MM`. Both invocations can write to GitHub. The offline unit tests mock all GitHub requests. Once a PR merges, the existing site deployment publishes the snapshot, its downloads and the updated report.
