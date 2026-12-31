import { useState } from "react";
import { CopyButton } from "../components/CopyButton";
import { Arrow, StatusIcon, ToolIcon } from "../components/Icons";
import { Picker } from "../components/Picker";
import { CalendarIcon, citationIcon } from "./ReportIcons";
import { REPO, SITE } from "../data";
import { download, finding, latest, months, number, percent, period, sum, type Counts, type Snapshot } from "./metrics";

const measures = [
  { label: "Failed", status: "failed", detail: "Failed on the first attempt", caption: "First attempts that failed", n: "initialFailures", d: "runs", base: "runs" },
  { label: "Rerun", status: "rerun", detail: "Rerun after a failure", caption: "Failures that were rerun", n: "retriedFailures", d: "initialFailures", base: "initial failures" },
  { label: "Passed on rerun", status: "passed", detail: "Passed on rerun", caption: "Retried failures that later passed", n: "recovered", d: "retriedFailures", base: "retried failures" },
] as const;
const methods = REPO + "/tree/main/scripts/actions-data";
const data = sum(latest.repositories);
const monthOptions = months.map(({ month }) => ({ value: month, label: period(month) }));

function Files({ month }: { month: string }) {
  return <span className="data-files">
    {(["csv", "json"] as const).map(ext =>
      <a key={ext} href={download(month, ext)} download aria-label={`Download ${period(month)} ${ext.toUpperCase()}`}>
        <Arrow direction="down" /> {ext.toUpperCase()}
      </a>)}
  </span>;
}

function Breakdown() {
  const [snapshot, setSnapshot] = useState(latest);
  const [metric, setMetric] = useState<number>(0);
  const { n, d, base, caption } = measures[metric];
  const ratio = (row: Counts) => row[d] ? row[n] / row[d] : -1;
  const rows = [...snapshot.repositories].sort((a, b) => ratio(b) - ratio(a) || b[d] - a[d]);
  return (
    <section id="repositories" data-outcome={n}>
      <div className="report-heading">
        <h2><a href="#repositories">By repository</a></h2>
        <div className="report-month">
          <CalendarIcon />
          <Picker label="Report month" value={snapshot.month} items={monthOptions}
            onChange={month => setSnapshot(months.find(m => m.month === month)!)} />
        </div>
      </div>
      <div className="measure-switch choice-list" role="group" aria-label="Compare outcomes">
        {measures.map(({ label, status }, i) =>
          <button type="button" key={label} aria-pressed={i === metric} onClick={() => setMetric(i)}>
            <StatusIcon status={status} />{label}
          </button>)}
      </div>
      <p role="status">{caption} in {period(snapshot.month)}, divided by all {base} in each sample.
        {" "}Small samples can swing sharply. N/A means there were no {base}.</p>
      <table className="repo-bars">
        <caption className="sr-only">{measures[metric].label} by repository, {period(snapshot.month)}</caption>
        <thead><tr><th>Repository</th><th>Share</th><th>Count</th></tr></thead>
        <tbody>
          {rows.map(row => (
            <tr key={row.repo}>
              <th scope="row"><a href={`https://github.com/${row.repo}/actions`}>{row.repo}</a></th>
              <td>
                <span className="report-bar" aria-hidden="true" data-unavailable={!row[d] || undefined}><span style={{ width: Math.max(0, ratio(row) * 100) + "%" }} /></span>
                {percent(row[n], row[d])}
              </td>
              <td>{row[n]} of {row[d]}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </section>
  );
}

function Citation({ snapshot }: { snapshot: Snapshot }) {
  return <CopyButton label="Copy citation" icon={citationIcon}
    value={`ci-kit, GitHub Actions failures and reruns, ${period(snapshot.month)}. ${finding(snapshot)} ${SITE}/data#${snapshot.month}`} />;
}

function Month({ snapshot }: { snapshot: Snapshot }) {
  const row = sum(snapshot.repositories);
  const { month, collectedAt } = snapshot;
  return (
    <article id={month} className="data-month">
      <div className="report-heading">
        <h3><a href={"#" + month}>{period(month)}</a></h3>
        <Files month={month} />
      </div>
      <p>{finding(snapshot)}</p>
      <div className="report-heading">
        <span>Collected {collectedAt.slice(0, 10)} UTC · {number(row.sampled - row.runs)} excluded</span>
        <Citation snapshot={snapshot} />
      </div>
    </article>
  );
}

export function Research() {
  return (
    <main id="main" className="research">
      <div className="research-hero">
        <div className="wrap">
          <a className="report-learn" href="/learn#research">← Learn</a>
          <h1>GitHub Actions failures and reruns</h1>
          <p>{finding(latest)}</p>
          <nav aria-label="Report sections">
            <a href="#repositories">By repository</a>
            <a href="#history">Monthly data</a>
            <a href="#method">Method</a>
          </nav>
        </div>
      </div>
      <div className="wrap report-body">
        <section id="outcomes">
          <div className="report-heading">
            <h2><a href="#outcomes">{period(latest.month)}</a></h2>
            <div className="report-heading">
              <Files month={latest.month} />
              <Citation snapshot={latest} />
            </div>
          </div>
          <p>We sampled {number(data.sampled)} pull request workflow runs from {latest.repositories.length} public repositories.
            {" "}We included the {number(data.runs)} runs whose first and latest attempts both ended in success or failure.</p>
          <dl className="report-steps">
            {measures.map(({ detail, n, d, base }, i) => (
              <div key={n} id={n}>
                <dt><a href={"#" + n}><ToolIcon name={i === 0 ? "ci-doctor" : i === 1 ? "pr-brief" : "release"} />{detail}</a></dt>
                <dd><strong>{percent(data[n], data[d])}</strong>
                  <span>{number(data[n])} of {number(data[d])} {base}</span>
                </dd>
              </div>
            ))}
          </dl>
          <p>Among the {number(data.initialFailures)} initial failures, {number(data.initialFailures - data.retriedFailures)} had no retry when we collected the data.
            {" "}The recovery rate covers only failures that someone retried.</p>
          <div className="retry-example">
            <h3>Would you rerun this job?</h3>
            <p>In this sample log, <code>npm ci</code> stopped at <code>503 Service Unavailable</code>.
              {" "}Check whether the registry has recovered and whether the job is safe to repeat.
              {" "}A <a href="/learn/flaky-tests-and-retries">flaky test</a> needs a different check.</p>
            <a className="button primary compact" href="/examples/ci-doctor">Try the npm 503 example <Arrow /></a>
          </div>
        </section>
        <Breakdown />
        <section id="history">
          <h2><a href="#history">Monthly data</a></h2>
          <p>Each snapshot covers runs created during one UTC month. Use the dated links to cite a specific sample.</p>
          {months.map(snapshot => <Month snapshot={snapshot} key={snapshot.month} />)}
          <p>Deciding whether to retry a run? <a href="/examples/ci-doctor">Inspect a sample npm 503 failure</a> or
            {" "}<a href="/docs/ci-doctor#diagnose-one-job">add a read-only check to your workflow</a>.</p>
        </section>
        <section id="method">
          <h2><a href="#method">How we count</a></h2>
          <p>We selected {latest.repositories.length} public open-source repositories and queried the
            {" "}<a href="https://docs.github.com/en/rest/actions/workflow-runs">GitHub Actions API</a> for the newest
            {" "}{latest.limitPerRepo} completed <code>pull_request</code> workflow runs per repository, or all available runs if fewer.
            A single pull request can trigger several workflows. Each run counts once, regardless of its number of jobs or attempts.</p>
          <p>We compare the first attempt with the latest observed result for the same run ID.
            Both must be a success or failure. This excludes cancellations, skipped runs and other outcomes.
            {" "}<a href="https://docs.github.com/en/actions/how-tos/manage-workflow-runs/re-run-workflows-and-jobs">GitHub reruns</a> use the original commit and ref.
            A rerun can cover all jobs or just a subset. A later run on a new commit counts separately.</p>
          <p>The sample favors active projects and recent runs in each month. Teams and automated workflows can select which failures to retry.
            These rates describe this sample only. They cannot tell us how many failures would pass if everyone retried.
            Later reruns and deleted records can change the results of a fresh query.</p>
          <p>Only aggregate counts from public GitHub records are published. We collect no ci-kit usage data.
            {" "}<a href={methods}>Inspect the collector and reproduce the counts <Arrow direction="out" /></a></p>
          <h3>Related research</h3>
          <p><a href="https://arxiv.org/abs/2602.02307">Understanding and Detecting Flaky Builds in GitHub Actions</a> studied
            {" "}1,960 Java projects. <a href="https://binlin.info/downloads/Huang2026a.pdf">On the Reruns of GitHub Actions Workflows</a> distinguishes
            job retries from full workflow retries. Their sampling and definitions differ from ours.</p>
          <p>For a worked example, see <a href="/learn/prove-ci-failure">a failure that needed a code change</a> or
            {" "}<a href="/learn/diagnose-github-actions">diagnose a failed run from its URL</a>.</p>
        </section>
      </div>
    </main>
  );
}
