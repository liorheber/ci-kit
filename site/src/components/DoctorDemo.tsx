import { useState } from "react";
import { Guide } from "./Guide";
import "./doctor-demo.css";

const outcomes = {
  passed: "Retry passed on the same commit",
  failed: "Retry failed on the same commit",
  later: "A later commit passed",
  pending: "No follow-up observed",
};

type Incident = {
  run: number;
  date: string;
  outcome: keyof typeof outcomes;
  note: string;
  pr?: number;
};

type Example = {
  label: string;
  job: string;
  command: string;
  log: string;
  evidence: string;
  diagnosis: string;
  decision: "rerun" | "fix" | "review";
  recommendation: string;
  advice: string;
  reproduce?: string;
  recovery?: "retry" | "gofmt";
  history: Incident[];
  guide: string;
  mood: "guide" | "curious" | "working" | "alert";
};

const examples: Example[] = [
  {
    label: "Registry outage",
    job: "Install dependencies",
    command: "npm ci",
    log: "npm error code E503",
    evidence: "npm error 503 Service Unavailable - GET https://registry.npmjs.org/ms",
    diagnosis: "The npm registry returned HTTP 503. This looks like a temporary outage.",
    decision: "rerun",
    recommendation: "Retry failed jobs",
    recovery: "retry",
    advice: "Wait for npm to recover. The watchdog can retry failed jobs and their dependents once.",
    history: [
      { run: 312, date: "Apr 2", outcome: "passed", note: "The install worked again after five minutes." },
      { run: 328, date: "Apr 5", outcome: "failed", note: "The registry was still down. Check npm status first." },
      { run: 357, date: "Apr 16", outcome: "passed", note: "Waited for the registry incident to clear." },
      { run: 391, date: "Apr 29", outcome: "passed", note: "The same lockfile worked on the second attempt." },
      { run: 408, date: "May 6", outcome: "passed", note: "Retried after npm recovered. No code changes needed." },
    ],
    mood: "curious",
    guide: "I only count a retry once I’ve seen its result. The record stays in your repo, without the raw logs.",
  },
  {
    label: "Unit test",
    job: "Test invoices",
    command: "go test ./...",
    log: "--- FAIL: TestInvoice (0.02s)",
    evidence: "invoice_test.go:42: got 13, want 12",
    diagnosis: "TestInvoice expected 12 but got 13. Check the assertion on line 42 and its fixture.",
    decision: "fix",
    recommendation: "Fix the failing test",
    reproduce: "go test ./... -run '^TestInvoice$'",
    advice:
      "Reproduce the mismatch on this commit, then check the invoice calculation before changing the expected value.",
    history: [
      { run: 347, date: "Apr 11", outcome: "failed", note: "The same assertion failed twice. Check the fixture." },
      { run: 385, date: "Apr 26", outcome: "later", note: "Updated the tax rate in the invoice fixture.", pr: 91 },
      { run: 409, date: "May 7", outcome: "later", note: "Moved rounding to the final total.", pr: 103 },
    ],
    mood: "guide",
    guide:
      "I matched earlier failures by test name. For a code fix like this, I need a prepared branch to open a draft PR.",
  },
  {
    label: "Go format",
    job: "Check formatting",
    command: "golangci-lint run",
    log: "billing/invoice.go:8:1: File is not properly formatted (gofmt)",
    evidence: "billing/tax.go:4:1: File is not properly formatted (gofmt)",
    diagnosis: "Only formatting failed. Both Go files need gofmt.",
    decision: "fix",
    recommendation: "Open a draft fix PR",
    recovery: "gofmt",
    advice: "The watchdog can format both Go files and open a draft PR. Review the diff and CI before merging.",
    history: [
      { run: 325, date: "Apr 4", outcome: "later", note: "Ran gofmt locally and pushed the result." },
      { run: 359, date: "Apr 19", outcome: "later", note: "Reviewed the formatting diff before merging.", pr: 84 },
      { run: 411, date: "May 8", outcome: "pending", note: "The draft is ready for review.", pr: 105 },
    ],
    mood: "working",
    guide: "I can format Go files automatically with permission. Opening a draft PR alone doesn’t count as a recovery.",
  },
  {
    label: "Deployment",
    job: "Deploy API",
    command: "kubectl rollout status deploy/api",
    log: 'Waiting for deployment "api" rollout to finish: 2 old replicas are pending termination...',
    evidence: "error: timed out waiting for the condition",
    diagnosis: "The rollout timed out. The log doesn’t say which version is live.",
    decision: "review",
    recommendation: "Request manual review",
    advice: "Check rollout events and the live release before retrying. Production may have changed already.",
    history: [
      { run: 366, date: "Apr 20", outcome: "later", note: "Checked the live version before rolling back." },
      {
        run: 402,
        date: "May 2",
        outcome: "pending",
        note: "Two replicas updated before the timeout. Check pod health.",
      },
    ],
    mood: "alert",
    guide: "I’d stop here. Even a successful retry in the past can’t tell me whether it’s safe to deploy again.",
  },
];

function memorySummary(history: Incident[]) {
  const count = (state: Incident["outcome"]) => history.filter(({ outcome }) => outcome === state).length;
  const retries = count("passed") + count("failed");
  if (retries > 1) return `${count("passed")} of ${retries} previous retries passed`;
  const prs = history.filter(({ pr }) => pr).length;
  return `${history.length} related failures · ${prs ? prs + " fix PRs" : count("pending") + " unresolved"}`;
}

function OutcomeIcon({ outcome }: { outcome: Incident["outcome"] }) {
  const glyph =
    outcome === "pending"
      ? "M3 6h2v2H3zm3 0h2v2H6zm3 0h2v2H9z"
      : outcome === "failed"
        ? "M4 3h1v1h1v1h2V4h1V3h1v1h1v1h-1v1H9v2h1v1h1v1h-1v1H9v-1H8V9H6v1H5v1H4v-1H3V9h1V8h1V6H4V5H3V4h1z"
        : "M2 6h2v1h1v1h1V7h1V6h1V5h1V4h1V3h1v1h1v1h-1v1h-1v1H9v1H8v1H7v1H6v1H5v-1H4V9H3V8H2z";
  return (
    <svg aria-hidden="true" width="28" height="28" viewBox="0 0 14 14" shapeRendering="crispEdges">
      <path fill="var(--color-ink)" d="M3 0h8v1h2v2h1v8h-1v2h-2v1H3v-1H1v-2H0V3h1V1h2Z" />
      <path fill="currentColor" d="M3 1h8v1h1v1h1v8h-1v1h-1v1H3v-1H2v-1H1V3h1V2h1Z" />
      <path fill="white" opacity=".7" d="M3 1h8v1H3zM2 2h1v1H2zM1 3h1v3H1z" />
      <path fill="var(--color-ink)" d={glyph} />
    </svg>
  );
}

function Memory({
  history,
  selected,
  select,
}: {
  history: Incident[];
  selected: Incident;
  select: (incident: Incident) => void;
}) {
  return (
    <section className="doctor-memory" aria-label="Repository memory">
      <div className="doctor-branch">
        <strong>Repository memory</strong>
        <code>
          <svg
            aria-hidden="true"
            width="16"
            height="16"
            viewBox="0 0 16 16"
            fill="none"
            stroke="currentColor"
            strokeWidth="1.5"
          >
            <circle cx="4" cy="3" r="2" />
            <circle cx="4" cy="13" r="2" />
            <circle cx="12" cy="4" r="2" />
            <path d="M4 5v6M12 6c0 4-8 1-8 5" />
          </svg>
          ci-doctor-history
        </code>
      </div>
      <h3>{memorySummary(history)}</h3>
      <p className="history-prompt">Pick a run to see the outcome and note</p>
      <div className="doctor-track" role="group" aria-label="Explore previous runs">
        {history.map((incident) => (
          <button
            key={incident.run}
            data-outcome={incident.outcome}
            aria-pressed={selected === incident}
            aria-label={`Run #${incident.run}, ${incident.date}, ${outcomes[incident.outcome]}`}
            onClick={() => select(incident)}
          >
            <OutcomeIcon outcome={incident.outcome} />
            <span>#{incident.run}</span>
          </button>
        ))}
      </div>
      <div className="doctor-entry" aria-live="polite" aria-atomic="true">
        <strong>
          {selected.date} · {selected.pr && `Fix PR #${selected.pr} · `}
          {outcomes[selected.outcome]}
        </strong>
        <p>Maintainer note · “{selected.note}”</p>
      </div>
    </section>
  );
}

function historyTip(sample: Example, incident: Incident) {
  if (sample.decision === "rerun") {
    const prior = sample.history.slice(0, sample.history.indexOf(incident) + 1);
    const passes = prior.filter((item) => item.outcome === "passed").length;
    if (prior.length === 1)
      return "This was our first recorded retry. When it passed, the watchdog updated the original failure in Git.";
    return `After #${incident.run}, ${passes} of ${prior.length} retries had passed. That history helps you decide, but it can’t authorize a rerun.`;
  }
  if (incident.outcome === "failed")
    return "The same test failed twice on this commit. A maintainer left a note so the next reviewer would know where to look.";
  if (incident.outcome === "pending")
    return "We have a maintainer note for this run. I’ll keep the outcome open until the watchdog observes a follow-up.";
  return `A new commit passed after #${incident.run}. The history links to the diff so you can check what actually changed.`;
}

export function MemoryExample() {
  const registry = examples[0];
  const [past, select] = useState(registry.history[0]);
  return (
    <figure className="doc-example">
      <figcaption>
        Registry outages <span>Sample history</span>
      </figcaption>
      <Memory history={registry.history} selected={past} select={select} />
      <Guide
        topic="ci-doctor"
        mood={past.outcome === "passed" ? "happy" : "alert"}
        message={historyTip(registry, past)}
      />
    </figure>
  );
}

export function DoctorDemo() {
  const [sample, choose] = useState(examples[0]);
  const [past, select] = useState<Incident>();
  const mood = past
    ? ({ passed: "happy", failed: "alert", later: "guide", pending: "curious" } as const)[past.outcome]
    : sample.mood;
  return (
    <>
      <div className="demo-grid doctor-demo">
        <div className="demo-panel">
          <h3>Choose a sample failure</h3>
          <div className="demo-options" role="group" aria-label="Sample CI failures">
            {examples.map((item) => (
              <button
                key={item.label}
                aria-pressed={sample === item}
                onClick={() => {
                  choose(item);
                  select(undefined);
                }}
              >
                {item.label}
              </button>
            ))}
          </div>
          <div className="doctor-log">
            <div>
              <strong>× {sample.job}</strong> Attempt 1
            </div>
            <pre>
              <span>$ {sample.command}</span>
              {"\n"}
              {sample.log}
              {"\n"}
              <mark>{sample.evidence}</mark>
            </pre>
          </div>
          <p className="doctor-diagnosis" aria-live="polite">
            {sample.diagnosis}
          </p>
        </div>
        <div className="demo-panel">
          <div role="status" aria-atomic="true">
            <div className="doctor-heading">
              <h3>{sample.recommendation}</h3>
              <code>{sample.decision}</code>
            </div>
            <p>
              {sample.advice}
              {sample.recovery && (
                <>
                  {" "}
                  <a href="/docs/ci-doctor#authorize-recovery">Requires authorization</a>.
                </>
              )}
            </p>
            {sample.reproduce && <code className="doctor-repro">{sample.reproduce}</code>}
          </div>
          <Memory
            history={sample.history}
            selected={past ?? sample.history[sample.history.length - 1]}
            select={select}
          />
        </div>
      </div>
      <Guide topic="ci-doctor" mood={mood} message={past ? historyTip(sample, past) : sample.guide} />
    </>
  );
}
