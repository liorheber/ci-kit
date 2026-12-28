import { DoctorScene } from "./ToolScene";
import { Picker } from "./Picker";
import { useId, useRef, useState } from "react";
import { Arrow, DecisionIcon, GitHub, ToolIcon } from "./Icons";
import { Guide } from "./Guide";
import { DoctorMemory, HistoryPreview, sampleRun } from "./DoctorMemory";
import { cases, type Case } from "./doctor-cases";
import "./doctor-demo.css";

const stages = [
  "Failed job",
  "Log evidence",
  "Repository memory",
  "LLM diagnosis",
  "Jev scores",
  "Recommendation",
  "Outcome",
] as const;
type Stage = (typeof stages)[number];
const checks = ["Both available", "Disagreement", "Missing provider"] as const;
type Check = (typeof checks)[number];

function Log({ sample }: { sample: Case }) {
  return (
    <div className="flow-window flow-run case-log">
      <h3>
        <GitHub /> Sample run #{sampleRun(sample.id)} <span>Attempt 1</span>
      </h3>
      <div className="case-variants">
        {cases.map((item) => (
          <div key={item.id} className="mono" aria-hidden={item !== sample}>
            <strong><span className="sr-only">Failed job</span>{item.job}</strong>
            <pre>$ {item.command}{"\n"}{item.context}</pre>
            <mark>{item.evidence}</mark>
          </div>
        ))}
      </div>
    </div>
  );
}

function Scores({ sample, check }: { sample: Case; check: Check }) {
  if (check === "Missing provider")
    return <p>Jev is required for this example, but its provider didn’t respond. No scores are available.</p>;
  const scores =
    check === "Disagreement" ? (sample.decision === "rerun" ? [12, 91] : [92, 8]) : [sample.retry, sample.fix];
  return (
    <dl className="case-scores" aria-label="Simulated Jev scores">
      {["Safe to retry", "Code fix needed"].map((name, i) => (
        <div key={name}>
          <dt>{name}</dt>
          <dd>
            <span className="case-track">
              <i style={{ width: scores[i] + "%" }} />
            </span>
            <strong className="mono">{scores[i]}%</strong>
          </dd>
        </div>
      ))}
    </dl>
  );
}

type DoctorDemoProps = { caseId?: string; onCaseChange?: (id: string) => void };

export function DoctorDemo({ caseId, onCaseChange }: DoctorDemoProps) {
  const [ai, setAI] = useState(true);
  const [localId, setLocalId] = useState(cases[0].id);
  const sample = cases.find(({ id }) => id === (caseId ?? localId)) ?? cases[0];

  function choose(item: Case) {
    setLocalId(item.id);
    onCaseChange?.(item.id);
  }

  return (
    <div className="doctor-demo">
      <div className="case-tools">
        <div className="demo-options segments" role="group" aria-label="Sample CI failures">
          {cases.map((item) => (
            <button key={item.id} aria-pressed={sample === item} onClick={() => choose(item)}>
              {item.label}
            </button>
          ))}
        </div>
        <div className="case-picker">
          <Picker
            doctor
            label="Failure"
            items={cases.map(({ id, label }) => ({ value: id, label }))}
            value={sample.id}
            onChange={(id) => choose(cases.find((item) => item.id === id)!)}
          />
        </div>
      </div>
      <div className="case-stage">
        <DoctorScene active={sample.id} />
        <Investigation key={sample.id} sample={sample} ai={ai} setAI={setAI} />
      </div>
    </div>
  );
}

function Investigation({ sample, ai, setAI }: { sample: Case; ai: boolean; setAI: (value: boolean) => void }) {
  const panelId = useId();
  const [expanded, setExpanded] = useState(false);
  const [stage, setStage] = useState<Stage>("Failed job");
  const [check, setCheck] = useState<Check>("Both available");
  const panel = useRef<HTMLDivElement>(null);
  const path: readonly Stage[] = ai ? stages : stages.filter((name) => name !== "LLM diagnosis" && name !== "Jev scores");
  const index = path.indexOf(stage);
  const next = path[index + 1];
  const blocked = check !== "Both available";
  const decision = blocked ? "review" : sample.decision;
  const result = blocked ? "Request manual review" : sample.next;
  const prevented =
    check === "Disagreement"
      ? "Jev and the diagnosis disagree. A maintainer must review the evidence."
      : "A required provider is unavailable. CI Doctor won’t switch providers or act without that check.";
  const notes: Record<Stage, string> = {
    "Failed job": sample.job,
    "Log evidence": "Local rules",
    "Repository memory": sample.history,
    "LLM diagnosis": "Cause and suggested fix",
    "Jev scores": "Independent safety check",
    Recommendation: result,
    Outcome: blocked ? "Awaiting review" : "Watch for a follow-up",
  };
  const tips: Record<Stage, string> = {
    "Failed job": ai
      ? "These logs and scores are simulated. Try local rules to see the diagnosis without AI."
      : "Local rules can check the logs and past runs without sending data to a model.",
    "Log evidence": ai
      ? "A model can’t override a rule that blocks a retry."
      : "Use --log to check a saved failure log offline.",
    "Repository memory": sample.id === "recurring"
      ? "Two failed retries and no passes block another automatic retry."
      : "CI Doctor matches the workflow, job, step, error category and identifier.",
    "LLM diagnosis": "CI Doctor never executes a model’s commands or commits its code.",
    "Jev scores": "Try a disagreement to see when CI Doctor asks for review.",
    Recommendation: "Inline mode only reports findings. Recovery requires permission.",
    Outcome: "The watchdog updates history when it observes a follow-up run.",
  };

  function show(name: Stage) {
    setStage(name);
    setExpanded(true);
    // History and outcome shortcuts jump into a panel that can start below the fold.
    requestAnimationFrame(() => {
      const node = panel.current;
      if (!node) return;
      if (!expanded) node.focus({ preventScroll: true });
      const top = node.getBoundingClientRect().top;
      if (top < 72 || top + Math.min(node.offsetHeight, 430) > window.innerHeight)
        node.scrollIntoView({ block: "start", behavior: "instant" });
    });
  }

  function detail() {
    switch (stage) {
      case "Failed job":
        return (
          <>
            <h3>{sample.job}</h3>
            <pre className="case-code">$ {sample.command}{"\n"}{sample.evidence}</pre>
            <p>{blocked ? prevented : ai ? sample.cause : sample.rule}</p>
            {ai && (
              <>
                <h4 className="case-credit">Independent Jev scores</h4>
                <Scores sample={sample} check={check} />
              </>
            )}
          </>
        );
      case "Log evidence":
        return (
          <>
            <h3>What the local rules found</h3>
            <pre className="case-code">{sample.context}{"\n"}{sample.evidence}</pre>
            <p>{sample.rule}</p>
            {sample.source && ai && (
              <>
                <h4>Source at the failed commit · invoice_test.go</h4>
                <pre className="case-code">{sample.source}</pre>
                <p>
                  With <code>--source</code>, the LLM can see up to nine lines from an eligible file.{" "}
                  <a href="/docs/ci-doctor#data-shared-with-providers">Review what’s shared</a>.
                </p>
              </>
            )}
          </>
        );
      case "Repository memory":
        return <DoctorMemory scenario={sample.id} />;
      case "LLM diagnosis":
        return (
          <>
            <h3>Likely cause</h3>
            <p>{sample.cause}</p>
            <h4>Suggested response</h4>
            <p>{sample.suggestion}</p>
            <h4>Suggested check</h4>
            <pre className="case-code">{sample.verify}</pre>
            <p className="case-muted">Review commands before running them. This example uses simulated evidence.</p>
          </>
        );
      case "Jev scores":
        return (
          <>
            <h3>Does the evidence support action?</h3>
            <div className="demo-options segments" role="group" aria-label="Simulate provider results">
              {checks.map((item) => (
                <button key={item} aria-pressed={check === item} onClick={() => setCheck(item)}>
                  {item}
                </button>
              ))}
            </div>
            <Scores sample={sample} check={check} />
            <p>
              Jev must score the proposed action at least 80% and the alternative at most 20%. Local rules and every
              required check must also agree.
            </p>
            <div className="case-verdict" role="status">
              {blocked
                ? prevented
                : sample.decision === "review"
                  ? sample.rule
                  : "Both scores support the local finding and the LLM agrees. Recovery still requires permission."}
            </div>
          </>
        );
      case "Recommendation":
        return (
          <>
            <div className="case-title">
              <h3>{result}</h3>
              <code>{decision}</code>
            </div>
            <p>{blocked ? prevented : sample.rule}</p>
            {ai && (
              <>
                <h4 className="case-credit">Independent Jev scores</h4>
                <Scores sample={sample} check={check} />
              </>
            )}
            <h4>What happens next</h4>
            <p>
              {blocked
                ? "No automatic action is eligible. Review the evidence before deciding what to do."
                : sample.permission}
            </p>
            <a href="/docs/ci-doctor#authorize-recovery">Recovery rules and permissions</a>
          </>
        );
      case "Outcome":
        return (
          <>
            <p>
              {blocked
                ? "The sample run remains unresolved. No retry or draft PR was requested. Previous outcomes are unchanged."
                : sample.outcome}
            </p>
            <DoctorMemory scenario={sample.id} outcome={!blocked} />
          </>
        );
    }
  }

  return (
    <>
      <div className="case-overview">
        <Log sample={sample} />
        <div className="case-route" aria-hidden="true">
          <ToolIcon name="ci-doctor" />
        </div>
        <div className="flow-window case-result" data-decision={decision}>
          <div role="status" className="case-variants">
            {cases.map((item) => (
              <div key={item.id} aria-hidden={item !== sample}>
                <h3><DecisionIcon decision={decision} /> {blocked ? result : item.next}</h3>
                <p>{blocked ? prevented : ai ? item.cause : item.rule}</p>
              </div>
            ))}
          </div>
          <button className="case-history case-variants" onClick={() => show("Repository memory")}>
            {cases.map((item) => (
              <span key={item.id} aria-hidden={item !== sample}>
                <HistoryPreview scenario={item.id} />
                {item.history} <Arrow />
              </span>
            ))}
          </button>
        </div>
      </div>
      <div className="case-controls">
        <button
          className="case-toggle"
          aria-expanded={expanded}
          aria-controls={panelId}
          onClick={() => expanded ? setExpanded(false) : show("Failed job")}
        >
          {expanded ? "Hide details" : decision === "rerun" ? "Why retry?" : decision === "fix" ? "Why fix?" : "Why review?"}
          <svg width="16" height="16" viewBox="0 0 16 16" fill="none" aria-hidden="true">
            <path d="m3 6 5 5 5-5" stroke="currentColor" strokeWidth="2" strokeLinejoin="round" />
          </svg>
        </button>
        <button onClick={() => show("Outcome")}>See the outcome <Arrow /></button>
      </div>
      <div className="case-investigation" id={panelId} hidden={!expanded} ref={panel} tabIndex={-1} role="region" aria-label="Investigation details">
        <div className="case-heading">
          <h3>{sample.label}</h3>
          <div className="case-mode segments" role="group" aria-label="Investigation mode">
            {["Local rules", "AI-assisted"].map((label) => (
              <button
                key={label}
                aria-pressed={ai === (label === "AI-assisted")}
                onClick={() => {
                  setAI(label === "AI-assisted");
                  setCheck("Both available");
                  if (label === "Local rules" && (stage === "LLM diagnosis" || stage === "Jev scores")) setStage("Recommendation");
                }}
              >
                {label}
              </button>
            ))}
          </div>
        </div>
        <div className="case-body">
          <div className="case-stages choice-list" role="group" aria-label="Investigation steps">
            {path.map((name) => (
              <button title={name} key={name} aria-pressed={stage === name} onClick={() => show(name)}>
                {name}
                <small>{notes[name]}</small>
              </button>
            ))}
          </div>
          <div className="case-picker">
            <Picker
              doctor
              label="Step"
              items={path.map((value) => ({ value, label: value }))}
              value={stage}
              onChange={show}
            />
          </div>
          <div className="case-detail">
            <div className="sr-only" aria-live="polite" aria-atomic="true">
              {stage}
            </div>
            <div className="case-findings">{detail()}</div>
            <div className="case-actions">
              {index > 0 && <button onClick={() => show(path[index - 1])}>Back</button>}
              <button
                className="button compact primary"
                onClick={() => {
                  if (!next) setCheck("Both available");
                  show(next ?? "Failed job");
                }}
              >
                {next ? "Next · " + next : "Start over"} <Arrow />
              </button>
            </div>
          </div>
        </div>
        <Guide
          topic="ci-doctor"
          mood={
            stage === "Outcome" && !blocked && (sample.id === "registry" || sample.id === "test")
              ? "happy"
              : decision === "review"
                ? "alert"
                : stage === "Failed job"
                  ? "curious"
                  : "working"
          }
          message={tips[stage]}
        />
      </div>
    </>
  );
}
