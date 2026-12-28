import { useRef, useState } from "react";
import { fontPolicy } from "../license";
import { CodeBlock } from "./CodeBlock";
import { Guide } from "./Guide";
import { Harbor } from "./ToolScene";
import "./license-demo.css";

const versions = [
  {
    version: "2.0.0",
    status: "Blocked",
    terms: "Personal use only. Credit the author.",
    note: "For store receipts, ",
    tip: "The store needs commercial use. Check which font version receipt-pdf pulls into your lockfile.",
  },
  {
    version: "1.9.0",
    status: "Allowed",
    terms: "Commercial use permitted. Credit the author.",
    note: "Keep the author credit. The policy treats attribution as a warning.",
    tip: "A warning can carry work to do. Verify how the license asks you to give credit.",
  },
  {
    version: "1.8.0",
    status: "Review",
    terms: "",
    note: "The package has no license text. Verify its terms with the maintainer.",
    tip: "Use --strict to fail CI when evidence is missing, even if no violation was found.",
  },
] as const;

export function LicenseDemo() {
  const [selected, select] = useState<(typeof versions)[number]>(versions[0]);
  const previous = useRef<HTMLButtonElement>(null);
  const [offline, setOffline] = useState(false);
  const { version, terms, tip } = selected;
  const status = offline ? "Review" : selected.status;
  const note = offline && terms
    ? "Local rules can’t answer these questions. Read the terms or authorize a Jev review."
    : selected.note;
  return (
    <div className="license-demo">
      <div className="demo-grid">
        <div className="demo-panel">
          <h3>Choose a font version</h3>
          <p className="demo-hint">Sample · receipt-pdf → ink-font</p>
          <div className="demo-options segments" role="group" aria-label="Font version">
            {versions.map((item) => (
              <button key={item.version} ref={item === versions[1] ? previous : undefined} aria-pressed={item === selected} onClick={() => select(item)}>
                <code>{item.version}</code>
              </button>
            ))}
          </div>
          <CodeBlock title=".ci-kit.yml" code={fontPolicy} />
        </div>
        <div className="demo-panel">
          <div className="license-header">
            <h3>Policy check</h3>
            <label><input type="checkbox" checked={!offline} onChange={(e) => setOffline(!e.target.checked)} /> Simulate AI review</label>
          </div>
          <div aria-live="polite" aria-atomic="true">
            <p className="demo-hint">{offline ? "Offline rules only" : "Simulated Jev review"} · No data sent</p>
            <div className="license-verdict" data-status={status}>
              <div>Commercial use<strong>{status}</strong></div>
              <div>Attribution<strong>{!offline && terms ? "Required" : "Unknown"}</strong></div>
            </div>
            <code>ink-font@{version} / LICENSE</code>
            <blockquote>{terms ? "“" + terms + "”" : "License file missing"}</blockquote>
            <p>
              {note}
              {status === "Blocked" && (
                <button className="license-try" onClick={() => {
                  select(versions[1]);
                  previous.current?.focus({ preventScroll: true });
                }}>try 1.9.0</button>
              )}
            </p>
          </div>
        </div>
        <Harbor status={status} />
      </div>
      <details className="license-detail">
        <summary>How does this affect CI?</summary>
        <p role="status">
          {status === "Blocked" ? "Exit 1. A requirement failed." :
            status === "Allowed" ? "Exit 0. Attribution is a warning in this policy." :
            "Exit 0 for review by default. Exit 1 with --strict."}
        </p>
        <p>
          Check your own dependencies locally first. Use <a href="/docs/license#review-terms-with-jev">Jev</a> only
          with permission to send the license text and policy questions.
        </p>
        <CodeBlock title="Offline check" code="ci-kit license --offline --strict --json" />
      </details>
      <Guide topic="license" mood={status === "Allowed" ? "happy" : status === "Blocked" ? "alert" : "curious"}
        message={offline && terms ? "The text is available locally. You can review the commercial use clause yourself." : tip} />
    </div>
  );
}
