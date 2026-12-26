import { PATTERN, MESSAGE, LINT_RULE } from "../workflows";
import { Guide } from "./Guide";
import { useState } from "react";
import { JEV_SCENARIOS, type JevQuestion } from "../data";
import { annotation, gate, weightedScore } from "../lib";
import { CopyButton } from "./CopyButton";
import { Gauge } from "./Gauge";
import "./review.css";

function RulePreview() {
  return (
    <>
      <h3>Catch new debug logs</h3>
      <p className="review-note">
        This rule scans added lines in TypeScript files. It runs locally without an API key.
      </p>
      <div className="review-code">
        <div className="review-bar">
          <code>.ci-kit.yml</code>
          <CopyButton value={LINT_RULE} />
        </div>
        <pre>{LINT_RULE.split(/([\w-]+:)/).map((part, i) => (i % 2 ? <span key={i}>{part}</span> : part))}</pre>
      </div>
    </>
  );
}

export function LintResult({ fixed, setFixed }: { fixed: boolean; setFixed: (value: boolean) => void }) {
  const additions = fixed ? [] : ["console.log(cart)"];
  const error = additions.findIndex((line) => PATTERN.test(line));
  const failed = error !== -1;

  return (
    <>
      <div className="review-heading">
        <h3>src/cart.ts</h3>
        <span className={failed ? "review-fail" : "review-pass"} role="status">
          {failed ? "1 error" : "Passed"}
        </span>
      </div>
      <div className="review-diff lint-diff mono" aria-label="Sample TypeScript diff">
        <div>
          <span>12</span>
          <code>function price(cart: Cart) {"{"}</code>
        </div>
        <div>
          <span>13</span>
          <code> console.log(cart.id)</code>
        </div>
        {additions.map((line, i) => (
          <div key={line} className="added">
            <span>{14 + i}</span>
            <code>+ {i === error ? <mark>{line}</mark> : line}</code>
          </div>
        ))}
        <div>
          <span>{14 + additions.length}</span>
          <code>{"  const { total, tax } = cart"}</code>
        </div>
        <div>
          <span>{15 + additions.length}</span>
          <code> return total + tax</code>
        </div>
        <div>
          <span>{16 + additions.length}</span>
          <code>{"}"}</code>
        </div>
      </div>
      <div className="review-finding" aria-live="polite">
        <strong>{failed ? `Line ${14 + error} · ${MESSAGE}` : "No new debug logs found."}</strong>
        <p className="review-note">The log on line 13 stays because it was already there.</p>
      </div>
      <button className="review-fix" onClick={() => setFixed(!fixed)}>
        {fixed ? "Restore log" : "Remove log"}
        <svg
          viewBox="0 0 16 16"
          width="16"
          height="16"
          fill="none"
          stroke="currentColor"
          strokeWidth="1.8"
          aria-hidden="true"
        >
          <path d={fixed ? "M6 2 2 6l4 4M2 6h8a4 4 0 1 1 0 8H6" : "m2 8 4 4 8-8"} />
        </svg>
      </button>
    </>
  );
}

function Slider({
  label,
  value,
  onChange,
  min = 0,
  max = 1,
  step = 0.01,
}: {
  label: string;
  value: number;
  onChange: (value: number) => void;
  min?: number;
  max?: number;
  step?: number;
}) {
  return (
    <label>
      {label} <span className="mono">{value.toFixed(2)}</span>
      <input
        type="range"
        min={min}
        max={max}
        step={step}
        value={value}
        onChange={(event) => onChange(Number(event.target.value))}
      />
    </label>
  );
}

export function JevLintDemo() {
  const [fixed, setFixed] = useState(false);
  const [weighted, setWeighted] = useState(false);
  const [scenario, setScenario] = useState(JEV_SCENARIOS[1]);
  const [questions, setQuestions] = useState(scenario.questions);
  const [fail, setFail] = useState(scenario.fail);
  const [warn, setWarn] = useState(scenario.warn);
  const [provider, setProvider] = useState<"typesafe" | "vercel">("vercel");

  function edit(id: string, patch: Partial<JevQuestion>) {
    setQuestions((items) => items.map((q) => (q.id === id ? { ...q, ...patch } : q)));
  }

  const score = weightedScore(questions);
  const verdict = gate(score, fail, warn);
  const severity = verdict === "fail" ? "error" : "warning";
  const message = `Check the migration rollout plan. (score ${score.toFixed(3)})`;
  const note =
    verdict === "pass"
      ? "No annotation. The score is below the warning threshold."
      : annotation(severity, scenario.file, scenario.line, `[risky-migration] ${message}`);

  const report = {
    ok: verdict !== "fail",
    command: "jev-lint",
    base: "c186265",
    head: "92e0013",
    findings:
      verdict === "pass"
        ? []
        : [
            {
              rule_id: "risky-migration",
              severity,
              file: scenario.file,
              line: scenario.line,
              message,
            },
          ],
    errors: verdict === "fail" ? 1 : 0,
    warnings: verdict === "warn" ? 1 : 0,
    jev_skipped: false,
    jev_requests: 1,
    jev_provider: provider,
    jev_wire: provider === "vercel" ? "evaluate" : "systemone",
    jev_results: [
      {
        rule_id: "risky-migration",
        score: Number(score.toFixed(3)),
        severity: verdict === "pass" ? undefined : severity,
        questions: questions.map(({ id, ...q }) => ({
          key: `risky-migration__${id}`,
          ...q,
          invert: q.invert || undefined,
          value: Number((q.invert ? 1 - q.probability : q.probability).toFixed(3)),
        })),
      },
    ],
  };

  const feedback = weighted
    ? {
        pass: "The sample score is below both thresholds. This change passes without a warning.",
        warn: "The score reached the warning threshold. Jev flags the migration for review and lets the check pass.",
        fail: "The score reached the failure threshold. Try a safer migration or adjust the weights to see what changes.",
      }[verdict]
    : fixed
      ? "That fixed it! Only the old log remains, so the rule passes. Push the fix to rerun the check on your PR."
      : "I found a new log on line 14. Remove it to see the check pass, then try Weighted Jev for a rule that needs judgment.";

  return (
    <>
      <div className="demo-grid review-demo">
        <div className="demo-panel">
          <div className="demo-options review-tabs" role="group" aria-label="Lint rule type">
            <button aria-pressed={!weighted} onClick={() => setWeighted(false)}>
              Local rule
            </button>
            <button aria-pressed={weighted} onClick={() => setWeighted(true)}>
              Weighted Jev
            </button>
          </div>
          {!weighted ? (
            <RulePreview />
          ) : (
            <>
              <h3>Check migration risk</h3>
              <p className="review-note">
                Jev combines model answers by weight. Try these sample probabilities without sending code to a provider.
              </p>
              <div className="demo-options review-scenarios">
                {JEV_SCENARIOS.map((item) => (
                  <button
                    key={item.id}
                    aria-pressed={item === scenario}
                    onClick={() => {
                      setScenario(item);
                      setQuestions(item.questions);
                    }}
                  >
                    {item.name}
                  </button>
                ))}
              </div>
              <p className="review-note">{scenario.summary}</p>
              <details className="review-details">
                <summary>Adjust weights and probabilities</summary>
                <p className="review-note">Invert a question when a “yes” reduces risk.</p>
                {questions.map((q) => (
                  <fieldset key={q.id} className="review-question">
                    <legend>{q.question}</legend>
                    <div className="review-sliders">
                      <Slider
                        label="Weight"
                        value={q.weight}
                        min={0.05}
                        step={0.05}
                        onChange={(weight) => edit(q.id, { weight })}
                      />
                      <Slider
                        label="Probability"
                        value={q.probability}
                        onChange={(probability) => edit(q.id, { probability })}
                      />
                      <label className="invert">
                        <input
                          type="checkbox"
                          checked={q.invert}
                          onChange={(event) => edit(q.id, { invert: event.target.checked })}
                        />
                        Invert
                      </label>
                    </div>
                  </fieldset>
                ))}
              </details>
            </>
          )}
        </div>

        <div className="demo-panel">
          {!weighted ? (
            <LintResult fixed={fixed} setFixed={setFixed} />
          ) : (
            <>
              <Gauge score={score} warn={warn} fail={fail} />
              <div className="review-sliders">
                <Slider
                  label="Warn at"
                  value={warn}
                  min={0.01}
                  max={Math.round(fail * 100 - 1) / 100}
                  onChange={setWarn}
                />
                <Slider label="Fail at" value={fail} min={Math.round(warn * 100 + 1) / 100} onChange={setFail} />
              </div>
              <h3>GitHub annotation</h3>
              <pre className="review-output">{note}</pre>
              <details className="review-details">
                <summary>Provider and sample JSON</summary>
                <div className="demo-options">
                  {(["vercel", "typesafe"] as const).map((id) => (
                    <button key={id} aria-pressed={provider === id} onClick={() => setProvider(id)}>
                      {id === "vercel" ? "Vercel AI Gateway" : "TypeSafe"}
                    </button>
                  ))}
                </div>
                <p className="review-note mono">{provider === "vercel" ? "POST /v1/evaluate" : "POST /v1/systemone"}</p>
                <pre className="review-output" tabIndex={0}>
                  {JSON.stringify(report, null, 2)}
                </pre>
              </details>
            </>
          )}
        </div>
      </div>
      <Guide topic="jev-lint" message={feedback} mood={(weighted ? verdict === "pass" : fixed) ? "happy" : "alert"} />
    </>
  );
}
