import { useRef, useState } from "react";
import { Arrow, GitHub } from "./Icons";
import { Guide } from "./Guide";
import { DoctorMemory } from "./DoctorMemory";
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
    <div className="case-log">
      <div>
        <strong>× {sample.job}</strong> Attempt 1
      </div>
      <pre>
        <span>$ {sample.command}</span>
        {"\n"}
        {sample.context}
        {"\n"}
        <mark>{sample.evidence}</mark>
      </pre>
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

export function DoctorDemo() {
  const [sample, choose] = useState(cases[0]);
  const [ai, setAI] = useState(true);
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
      ? "Follow this sample run with me. I’ll show you what the LLM noticed and how Jev checked the recommendation."
      : "Local rules can diagnose failures and consult repository memory without sending anything to a model.",
    "Log evidence":
      "I start with local rules. They decide which actions are eligible, even when a model suggests something else.",
    "Repository memory":
      "I match the workflow, job, step, category and error identifier. Two failed retries and no passes mean manual review.",
    "LLM diagnosis": "The LLM suggests a fix and a way to verify it. I never execute its commands or commit its code.",
    "Jev scores":
      "Jev scores each question independently. Try a disagreement or a missing provider to see what stops automatic recovery.",
    Recommendation:
      "A recommendation isn’t permission. Inline mode is always read-only. Recovery requires explicit approval on an eligible run.",
    Outcome: "A request alone leaves the incident open. The watchdog updates history when it observes a follow-up.",
  };

  function selectSample(item: Case) {
    choose(item);
    setCheck("Both available");
  }

  function show(name: Stage) {
    setStage(name);
    if (panel.current && panel.current.getBoundingClientRect().top < 72)
      panel.current.scrollIntoView({ block: "start", behavior: "instant" });
  }

  function detail() {
    switch (stage) {
      case "Failed job":
        return (
          <>
            <Log sample={sample} />
            <div className="case-title">
              <h3>{result}</h3>
              <code>{decision}</code>
            </div>
            <p>{blocked ? prevented : ai ? sample.cause : sample.rule}</p>
            {ai && (
              <>
                <h4 className="case-credit">Independent Jev scores</h4>
                <Scores sample={sample} check={check} />
              </>
            )}
            <button className="case-history" onClick={() => show("Repository memory")}>
              <svg
                width="16"
                height="16"
                viewBox="0 0 16 16"
                stroke="currentColor"
                strokeWidth="1.6"
                fill="none"
                aria-hidden="true"
              >
                <circle cx="4" cy="3" r="2" />
                <circle cx="12" cy="4" r="2" />
                <circle cx="4" cy="13" r="2" />
                <path d="M4 5v6m8-5c0 5-8 2-8 5" />
              </svg>{" "}
              {sample.history} <Arrow />
            </button>
          </>
        );
      case "Log evidence":
        return (
          <>
            <h3>What the local rules found</h3>
            <Log sample={sample} />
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
            <div className="demo-options" role="group" aria-label="Simulate provider results">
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
    <div className="doctor-demo">
      <div className="case-tools">
        <div className="case-heading">
          <h3>
            <GitHub /> GitHub Actions · Sample run #412
          </h3>
          <div className="case-mode" role="group" aria-label="Investigation mode">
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
        <div className="demo-options" role="group" aria-label="Sample CI failures">
          {cases.map((item) => (
            <button key={item.id} aria-pressed={sample === item} onClick={() => selectSample(item)}>
              {item.label}
            </button>
          ))}
        </div>
        <label className="case-picker">
          Failure
          <select value={sample.id} onChange={(event) => selectSample(cases[event.target.selectedIndex])}>
            {cases.map((item) => (
              <option key={item.id} value={item.id}>
                {item.label}
              </option>
            ))}
          </select>
        </label>
      </div>
      <div className="case-body" ref={panel}>
        <div className="case-stages" role="group" aria-label="Investigation steps">
          {path.map((name, i) => (
            <button title={name} key={name} aria-pressed={stage === name} onClick={() => show(name)}>
              <span className="mono">{i + 1}</span>
              <span className="max-[861px]:sr-only">
                {name}
                <small>{notes[name]}</small>
              </span>
            </button>
          ))}
        </div>
        <div className="case-detail">
          <div className="case-step" aria-live="polite" aria-atomic="true">
            {index + 1} / {path.length} · {stage} <span>{sample.label}</span>
          </div>
          <div className="case-findings">{detail()}</div>
          <div className="case-actions">
            <button disabled={!index} onClick={() => show(path[index - 1])}>
              Back
            </button>
            <button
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
  );
}
