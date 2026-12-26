import { useMemo, useState } from "react";
import { JEV_SCENARIOS, type JevQuestion } from "../data";
import { annotation, gate, weightedScore } from "../lib";
import { Gauge } from "./Gauge";

export function JevLintDemo({ compact = false }: { compact?: boolean }) {
  const [scenarioId, setScenarioId] = useState(JEV_SCENARIOS[1].id);
  const scenario = JEV_SCENARIOS.find((s) => s.id === scenarioId) ?? JEV_SCENARIOS[0];
  const [questions, setQuestions] = useState<JevQuestion[]>(scenario.questions);
  const [fail, setFail] = useState(0.8);
  const [warn, setWarn] = useState(0.55);
  const [provider, setProvider] = useState<"typesafe" | "vercel">("vercel");

  function loadScenario(id: string) {
    const next = JEV_SCENARIOS.find((s) => s.id === id) ?? JEV_SCENARIOS[0];
    setScenarioId(next.id);
    setQuestions(next.questions.map((q) => ({ ...q })));
  }

  const score = useMemo(() => weightedScore(questions), [questions]);
  const verdict = gate(score, fail, warn);
  const severity = verdict === "fail" ? "error" : "warning";
  const note =
    verdict === "pass"
      ? "No annotation. Score stayed under the warn marker."
      : annotation(
          severity,
          scenario.file,
          scenario.line,
          "[risky-migration] Flag unsafe schema changes without a safe rollout path",
        );

  const json = JSON.stringify(
    {
      ok: verdict !== "fail",
      command: "jev-lint",
      jev_requests: 1,
      jev_provider: provider,
      jev_wire: provider === "vercel" ? "evaluate" : "systemone",
      jev_results: [
        {
          rule_id: "risky-migration",
          score: Number(score.toFixed(3)),
          questions: questions.map((q) => ({
            question: q.question,
            weight: q.weight,
            probability: q.probability,
            invert: q.invert,
            value: Number((q.invert ? 1 - q.probability : q.probability).toFixed(3)),
          })),
        },
      ],
    },
    null,
    2,
  );

  return (
    <section id={compact ? undefined : "jev-lint"} className={compact ? "" : "border-t border-line py-16 md:py-24"}>
      <div className={compact ? "" : "mx-auto max-w-6xl px-4 sm:px-5"}>
        {!compact ? (
          <div className="mb-10 grid gap-6 md:grid-cols-[minmax(0,1.1fr)_minmax(0,0.9fr)] md:items-end">
            <h2 className="display text-4xl md:text-6xl">Rules first. One batched decision after.</h2>
            <p className="max-w-[52ch] text-[15px] leading-7 text-mute">
              Stage 1 is a changed-line scan with no model call. Stage 2 sends the diff once
              and fans every weighted question out in a single forward pass.
            </p>
          </div>
        ) : null}

        <div className="mb-4 grid grid-cols-1 gap-3 md:grid-cols-[1fr_auto_1fr] md:items-stretch">
          <div className="instrument rounded-sm p-4">
            <div className="mono text-[11px] text-brass">Stage 1</div>
            <div className="mt-1 text-lg">Deterministic rules</div>
            <p className="mt-2 text-sm leading-6 text-mute">
              Forbidden patterns, layers, pairs, limits. Published fixture time: 19 ms.
            </p>
          </div>
          <div className="hidden items-center px-2 text-signal md:flex">→</div>
          <div className="instrument rounded-sm p-4">
            <div className="flex items-center justify-between gap-2">
              <div className="mono text-[11px] text-brass">Stage 2</div>
              <div className="flex gap-1">
                {(["vercel", "typesafe"] as const).map((id) => (
                  <button
                    key={id}
                    type="button"
                    onClick={() => setProvider(id)}
                    className={`rounded-sm px-2 py-1 text-[11px] ${provider === id ? "tab-active" : "hairline text-mute"}`}
                  >
                    {id === "vercel" ? "AI Gateway" : "TypeSafe"}
                  </button>
                ))}
              </div>
            </div>
            <div className="mt-1 text-lg">One parallel forward pass</div>
            <p className="mono mt-2 text-[12px] leading-6 text-mute">
              {provider === "vercel" ? "POST /v1/evaluate" : "POST /v1/systemone"}
              <br />
              risky-migration__q0
              <br />
              risky-migration__q1
              <br />
              risky-migration__q2
            </p>
          </div>
        </div>

        <div className="grid grid-cols-1 gap-4 lg:grid-cols-[minmax(0,1.05fr)_minmax(0,0.95fr)]">
          <div className="instrument order-2 min-w-0 rounded-sm p-4 lg:order-1">
            <div className="mb-4 flex flex-wrap gap-2">
              {JEV_SCENARIOS.map((item) => (
                <button
                  key={item.id}
                  type="button"
                  onClick={() => loadScenario(item.id)}
                  className={`rounded-sm px-2.5 py-1.5 text-xs ${scenarioId === item.id ? "tab-active" : "hairline text-mute"}`}
                >
                  {item.name}
                </button>
              ))}
            </div>
            <div className="space-y-3">
              {questions.map((q, index) => (
                <div key={q.id} className="min-w-0 rounded-sm border border-line p-3">
                  <div className="text-sm leading-6 [overflow-wrap:anywhere]">{q.question}</div>
                  <div className="mt-3 grid gap-3 sm:grid-cols-2">
                    <label className="text-xs text-paper">
                      Weight {q.weight.toFixed(2)}
                      <input
                        type="range"
                        min={0.05}
                        max={0.9}
                        step={0.05}
                        value={q.weight}
                        onChange={(e) => {
                          const weight = Number(e.target.value);
                          setQuestions((prev) => prev.map((item, i) => (i === index ? { ...item, weight } : item)));
                        }}
                        className="mt-1 w-full"
                      />
                    </label>
                    <label className="text-xs text-paper">
                      Probability {q.probability.toFixed(2)}
                      <input
                        type="range"
                        min={0}
                        max={1}
                        step={0.01}
                        value={q.probability}
                        onChange={(e) => {
                          const probability = Number(e.target.value);
                          setQuestions((prev) =>
                            prev.map((item, i) => (i === index ? { ...item, probability } : item)),
                          );
                        }}
                        className="mt-1 w-full"
                      />
                    </label>
                  </div>
                  <label className="mt-3 flex flex-wrap items-center gap-2 text-xs text-mute">
                    <input
                      type="checkbox"
                      checked={q.invert}
                      onChange={(e) => {
                        const invert = e.target.checked;
                        setQuestions((prev) => prev.map((item, i) => (i === index ? { ...item, invert } : item)));
                      }}
                    />
                    invert: true
                    <span className="mono ml-auto text-paper">
                      value {(q.invert ? 1 - q.probability : q.probability).toFixed(2)}
                    </span>
                  </label>
                </div>
              ))}
            </div>
            <div className="mt-4 grid gap-3 sm:grid-cols-2">
              <label className="text-xs text-mute">
                Warn marker {warn.toFixed(2)}
                <input type="range" min={0.2} max={0.9} step={0.01} value={warn} onChange={(e) => setWarn(Number(e.target.value))} className="mt-1 w-full" />
              </label>
              <label className="text-xs text-mute">
                Fail marker {fail.toFixed(2)}
                <input type="range" min={0.3} max={0.95} step={0.01} value={fail} onChange={(e) => setFail(Number(e.target.value))} className="mt-1 w-full" />
              </label>
            </div>
          </div>

          <div className="order-1 space-y-4 lg:order-2">
            <div className="instrument rounded-sm p-4">
              <Gauge score={score} warn={warn} fail={fail} />
            </div>
            <div className="panel overflow-hidden rounded-sm">
              <div className="border-b border-line px-4 py-2 text-xs text-mute">GitHub annotation</div>
              <pre className="mono overflow-x-auto p-4 text-[12px] leading-6">{note}</pre>
            </div>
            {!compact ? (
              <div className="panel overflow-hidden rounded-sm">
                <div className="border-b border-line px-4 py-2 text-xs text-mute">--json</div>
                <pre className="mono max-h-[240px] overflow-auto p-4 text-[12px] leading-6">{json}</pre>
              </div>
            ) : null}
          </div>
        </div>
      </div>
    </section>
  );
}
