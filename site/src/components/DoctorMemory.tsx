import { Picker } from "./Picker";
import { useState } from "react";
import { Guide } from "./Guide";
import "./doctor-memory.css";

const outcomes = {
  passed: "Retry passed on the same commit",
  failed: "Retry failed on the same commit",
  later: "A later commit passed",
  pending: "Unresolved · awaiting a follow-up",
};

export type Scenario = "registry" | "test" | "format" | "deploy" | "recurring";

type Incident = {
  run: number;
  age: number;
  outcome: keyof typeof outcomes;
  note?: string;
  pr?: number;
  change?: string;
};

// Fictional run histories. Each history ends with the sample run shown in the demo.
const incidents: Record<Scenario, Incident[]> = {
  registry: [
    { run: 312, age: 155, outcome: "passed" },
    { run: 328, age: 138, outcome: "failed", note: "The registry was still down. Check npm status first." },
    { run: 357, age: 65, outcome: "passed" },
    { run: 391, age: 19, outcome: "passed", note: "The same lockfile worked on the second attempt." },
    { run: 408, age: 3, outcome: "passed", note: "Retried after npm recovered. No code changes needed." },
    { run: 412, age: 0, outcome: "passed", note: "Waited for the registry to recover before retrying." },
  ],
  test: [
    { run: 347, age: 104, outcome: "failed" },
    { run: 385, age: 25, outcome: "later", pr: 91, change: "Update the tax rate in the invoice fixture" },
    {
      run: 409,
      age: 2,
      outcome: "later",
      pr: 103,
      change: "Round the invoice total after discounts",
      note: "Rounding once after discounts fixed this mismatch.",
    },
    {
      run: 413,
      age: 0,
      outcome: "later",
      change: "Round the final invoice total once",
      note: "Rounding each item separately pushed the total up to 13.",
    },
  ],
  format: [
    { run: 325, age: 143, outcome: "later", change: "Format the billing package" },
    {
      run: 359,
      age: 60,
      outcome: "later",
      change: "Apply gofmt to invoice.go",
      pr: 84,
      note: "Reviewed the formatting diff before merging.",
    },
    {
      run: 411,
      age: 1,
      outcome: "pending",
      pr: 105,
      change: "Format the billing tests",
      note: "The draft is ready for review.",
    },
    { run: 414, age: 0, outcome: "pending", pr: 106, change: "Apply gofmt to both Go files" },
  ],
  deploy: [
    { run: 366, age: 55, outcome: "later", change: "Roll back the API release" },
    { run: 402, age: 7, outcome: "pending", note: "Two replicas updated before the timeout. Check pod health." },
    { run: 415, age: 0, outcome: "pending", note: "The release owner is checking the live version." },
  ],
  recurring: [
    { run: 339, age: 122, outcome: "failed" },
    { run: 405, age: 5, outcome: "failed", note: "The same image pull failed on a fresh runner." },
    { run: 416, age: 0, outcome: "pending", note: "Inspect the registry connection before trying another runner." },
  ],
};

export function sampleRun(scenario: Scenario) {
  return incidents[scenario].at(-1)!.run;
}

const steps: Record<Scenario, string> = {
  registry: "Install dependencies · E503",
  test: "Test invoices · TestInvoice",
  format: "Check formatting · gofmt",
  deploy: "Deploy API · rollout timeout",
  recurring: "Fetch build image · ECONNRESET",
};

function memorySummary(history: Incident[], outcome: boolean) {
  const passed = history.filter((record) => record.outcome === "passed").length;
  const retries = passed + history.filter((record) => record.outcome === "failed").length;
  if (retries > 1)
    return outcome ? `${passed} of ${retries} retries passed` : `${passed} of ${retries} previous retries passed`;
  const pending = history.filter((record) => record.outcome === "pending").length;
  const later = history.filter((record) => record.outcome === "later").length;
  return `${history.length} matches · ${pending ? pending + " unresolved" : later + " later commits passed"}`;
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

export function HistoryPreview({ scenario }: { scenario: Scenario }) {
  return (
    <span aria-hidden="true" className="history-preview">
      {incidents[scenario].slice(0, -1).map(({ run, outcome }) => (
        <span key={run} data-outcome={outcome}>
          <OutcomeIcon outcome={outcome} />
        </span>
      ))}
    </span>
  );
}

function RunDetails({ record, scenario }: { record: Incident; scenario: Scenario }) {
  const [open, setOpen] = useState<"run" | "change">();
  const { run, age, note, pr, change, outcome } = record;
  return (
    <div className="doctor-entry">
      <div aria-live="polite" aria-atomic="true">
        <strong>{outcomes[outcome]}</strong>
        {note && <p>Maintainer note · “{note}”</p>}
      </div>
      <div className="memory-links">
        <button aria-expanded={open === "run"} onClick={() => setOpen(open === "run" ? undefined : "run")}>
          Run #{run}
        </button>
        {change && (
          <button aria-expanded={open === "change"} onClick={() => setOpen(open === "change" ? undefined : "change")}>
            {pr ? (outcome === "pending" ? "Draft PR" : "Fix PR") + " #" + pr : "Compare commits"}
          </button>
        )}
        <span>{age ? age + (age === 1 ? " day ago" : " days ago") : "Today"}</span>
      </div>
      {open === "run" && (
        <div className="memory-record">
          <strong>
            Sample run #{run} · {steps[scenario]}
          </strong>
          <p>
            Attempt 1 failed.{" "}
            {outcome === "later"
              ? "The same workflow passed on a newer commit."
              : outcome === "pending"
                ? "No follow-up has been recorded yet."
                : `Attempt 2 ${outcome} on the same commit.`}
          </p>
        </div>
      )}
      {open === "change" && (
        <div className="memory-record">
          <strong>
            {pr ? "Sample PR #" + pr : "Later commit"} · {change}
          </strong>
          <p>
            {outcome === "pending"
              ? "Awaiting review. A draft alone doesn’t resolve a failure."
              : "CI passed on a later commit. Compare the changes to see what helped."}
          </p>
        </div>
      )}
    </div>
  );
}

function Cleanup({ history }: { history: Incident[] }) {
  const [days, setDays] = useState(90);
  const expired = history.filter(({ age, outcome, note }) => days > 0 && age > days && outcome !== "pending" && !note);
  return (
    <details className="memory-clean">
      <summary>Preview history cleanup</summary>
      <div className="memory-limit">
        <Picker
          doctor
          label="Expire eligible records after"
          value={days}
          onChange={setDays}
          items={[0, 30, 90, 180].map((value) => ({ value, label: value ? `${value} days` : "Off" }))}
        />
      </div>
      <p role="status">
        {!days
          ? "Age cleanup is off by default."
          : expired.length
            ? `Would expire ${expired.map(({ run }) => "#" + run).join(", ")}.`
            : "No records would expire."}{" "}
        {history.length - expired.length} of {history.length} matches would remain.
      </p>
      <p>
        Age cleanup keeps unresolved incidents and entries with notes. The branch’s README and <code>history.json</code>{" "}
        hold up to 100 failed steps, including those entries. Older commits stay in Git.
      </p>
    </details>
  );
}

function History({
  scenario,
  outcome = false,
  guide = false,
}: {
  scenario: Scenario;
  outcome?: boolean;
  guide?: boolean;
}) {
  const history = outcome ? incidents[scenario] : incidents[scenario].slice(0, -1);
  const [index, select] = useState(guide ? 0 : history.length - 1);
  const selected = history[index];
  return (
    <>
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

        <h3>{memorySummary(history, outcome)}</h3>
        <p className="history-prompt">Pick a run to explore matching failures</p>
        <div className="doctor-track" role="group" aria-label="Explore previous runs">
          {history.map((incident, i) => (
            <button
              key={incident.run}
              data-outcome={incident.outcome}
              aria-pressed={selected === incident}
              aria-label={`Run #${incident.run}, ${outcomes[incident.outcome]}`}
              onClick={() => select(i)}
            >
              <OutcomeIcon outcome={incident.outcome} />
              <span>#{incident.run}</span>
            </button>
          ))}
        </div>
        <RunDetails key={selected.run} record={selected} scenario={scenario} />
        <Cleanup history={history} />
      </section>
      {guide && (
        <Guide
          topic="ci-doctor"
          mood={selected.outcome === "passed" ? "happy" : "alert"}
          message={
            index === 0
              ? "I recorded a successful retry. Select the next run to see how the record changes."
              : `After #${selected.run}, ${history.slice(0, index + 1).filter((entry) => entry.outcome === "passed").length} of ${index + 1} retries had passed. History helps you decide, but it can’t authorize a rerun.`
          }
        />
      )}
    </>
  );
}

export function DoctorMemory({ scenario, outcome = false }: { scenario: Scenario; outcome?: boolean }) {
  return <History key={scenario + outcome} scenario={scenario} outcome={outcome} />;
}

export function MemoryExample() {
  return (
    <figure className="doc-example">
      <figcaption>
        Registry outages <span>Sample history</span>
      </figcaption>
      <History scenario="registry" guide />
    </figure>
  );
}
