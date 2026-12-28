import { Spaceport } from "./ToolScene";
import { useState } from "react";
import sample from "../release-sample.json";
import { Guide } from "./Guide";
import { ToolIcon } from "./Icons";
import "./release-demo.css";

const [blocker] = sample.quality.blockers;
const auth = sample.changes.find((change) => change.sha === blocker.sha)!;
const [evidence] = auth.evidence;
const migration = "If your session expires after seven days, sign in again.";

export function ReleaseDemo() {
  const [resolved, setResolved] = useState(false);
  return (
    <div className="release-demo">
      <div className="release-heading">
        <h3><ToolIcon name="release" />Release {sample.tag}</h3>
        <span>Local example · No GitHub writes</span>
      </div>
      <div className="release-review">
        <div className="release-evidence">
          <h4>PR #{auth.pr} · Authentication cleanup</h4>
          <div className="release-diff mono">
            <div>{evidence.path}:{evidence.line}</div>
            <del>− const SESSION_DAYS = 30</del>
            <ins>+ const SESSION_DAYS = 7</ins>
          </div>
          <strong>{resolved ? "Migration guidance added" : blocker.reason}</strong>
          <p>{resolved ? "Review the instruction in the customer notes." : blocker.fix}</p>
          {!resolved && <p className="release-verified">“{migration}”</p>}
          <button className="button compact primary release-apply" onClick={() => setResolved(!resolved)}>
            {resolved ? "Remove instruction" : "Add verified instruction"}
          </button>
        </div>
        <div className="release-notes" aria-live="polite" aria-atomic="true">
          <div className="release-title">
            <h4>Customer notes</h4>
            <strong data-ready={resolved}>{resolved ? "Ready for review" : "Draft · Review required"}</strong>
          </div>
          {sample.entries.map(({ section, text, sources }) => (
            <div className="release-entry" data-blocked={!resolved && sources.includes(auth.sha)} key={section}>
              <strong>{section}</strong>
              <p>{text}</p>
              {resolved && sources.includes(auth.sha) && <p className="release-instruction">{migration}</p>}
            </div>
          ))}
        </div>
        <Spaceport ready={resolved} />
      </div>
      <details className="release-sources">
        <summary>
          {sample.changes.length} commits → {sample.entries.length} entries · View sources
          <span>Omitted · 1 exact revert pair · 1 internal change</span>
        </summary>
        <ul>
          <li><b>#184</b> changed session length. <b>#185</b> fixed tax rounding.</li>
          <li><b>#181 + #182</b> share <code>Release-Group: csv</code>, so the export and its date filter share one entry.</li>
          <li><b>#183 + <code>2b627754</code></b> cancel out. The revert exactly reversed the billing analytics change in <code>beta.ts</code>.</li>
          <li><b>#186</b> sped up Linux builds. Customer notes omit this internal change.</li>
        </ul>
      </details>
      <Guide
        topic="release"
        mood={resolved ? "happy" : "alert"}
        message={resolved
          ? "The blocker is clear. Check the rollout and wording with your team before publishing."
          : "The PR simplifies authentication, but sessions now expire 23 days sooner. What should customers do?"}
      />
    </div>
  );
}
