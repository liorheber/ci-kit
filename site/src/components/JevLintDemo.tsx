import { useMemo, useState } from "react";
import { JEV_SCENARIOS, type JevQuestion } from "../data";
import { annotation, gate, weightedScore } from "../lib";

export function JevLintDemo() {
  const [scenarioId, setScenarioId] = useState(JEV_SCENARIOS[1].id);
  const scenario = JEV_SCENARIOS.find((s) => s.id === scenarioId) ?? JEV_SCENARIOS[0];
  const [questions, setQuestions] = useState<JevQuestion[]>(scenario.questions);
  const [fail, setFail] = useState(scenario.fail);
  const [warn, setWarn] = useState(scenario.warn);
  const [provider, setProvider] = useState<"typesafe" | "vercel">("vercel");

  function loadScenario(id: string) {
    const next = JEV_SCENARIOS.find((s) => s.id === id) ?? JEV_SCENARIOS[0];
    setScenarioId(next.id);
    setQuestions(next.questions.map((q) => ({ ...q })));
    setFail(next.fail);
    setWarn(next.warn);
  }

  const score = useMemo(() => weightedScore(questions), [questions]);
  const verdict = gate(score, fail, warn);
  const severity = verdict === "fail" ? "error" : "warning";
  const note =
    verdict === "pass"
      ? "No annotation. Score stayed under the warn threshold."
      : annotation(
          severity,
          scenario.file,
          scenario.line,
          `[risky-migration] Flag unsafe schema changes without a safe rollout path`,
        );

  const json = JSON.stringify(
    {
      ok: verdict !== "fail",
      command: "jev-lint",
      jev_skipped: false,
      jev_requests: 1,
      jev_provider: provider,
      jev_wire: provider === "vercel" ? "evaluate" : "systemone",
      jev_model: provider === "vercel" ? "typesafe-ai/jev-1.16.0" : "jev-latest",
      jev_results: [
        {
          rule_id: "risky-migration",
          score: Number(score.toFixed(3)),
          severity: verdict === "pass" ? "" : severity,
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
    <section id="jev-lint" className="border-t border-line py-20">
      <div className="mx-auto max-w-6xl px-4 sm:px-5">
        <div className="max-w-2xl">
          <h2 className="text-3xl font-semibold tracking-tight md:text-4xl">
            jev-lint spends nothing until a regex cannot settle the question
          </h2>
          <p className="mt-4 max-w-[65ch] text-[15px] leading-7 text-mute">
            Stage 1 runs deterministic rules on changed lines. Stage 2 batches every active
            question into one forward pass: TypeSafe <span className="mono text-paper">POST /v1/systemone</span>{" "}
            or Vercel AI Gateway <span className="mono text-paper">POST /v1/evaluate</span>. Weighted
            scores can invert a protective check so a yes lowers risk.
          </p>
        </div>

        <div className="mt-8 grid grid-cols-1 gap-3 md:grid-cols-2">
          <div className="panel min-w-0 rounded-2xl p-5">
            <div className="text-sm font-medium">Stage 1 · $0 deterministic rules</div>
            <p className="mt-2 text-sm leading-6 text-mute">
              Forbidden patterns, layer imports, paired files, and size limits. Changed lines
              only. No model call.
            </p>
            <pre className="mono mt-4 overflow-x-auto whitespace-pre-wrap break-all rounded-lg bg-ink p-3 text-[12px] leading-6 sm:whitespace-pre sm:break-normal">
{`forbidden:
  - id: no-moment
    pattern: "from ['\\"]moment['\\"]"
    paths: ["**/*.{ts,tsx}"]`}
            </pre>
          </div>
          <div className="panel min-w-0 rounded-2xl p-5">
            <div className="flex flex-wrap items-center justify-between gap-3">
              <div className="text-sm font-medium">Stage 2 · one batched evaluate</div>
              <div className="flex gap-1">
                {(["vercel", "typesafe"] as const).map((id) => (
                  <button
                    key={id}
                    type="button"
                    onClick={() => setProvider(id)}
                    className={`rounded-md px-2 py-1 text-[11px] ${
                      provider === id ? "tab-active" : "hairline text-mute"
                    }`}
                  >
                    {id === "vercel" ? "AI Gateway" : "TypeSafe"}
                  </button>
                ))}
              </div>
            </div>
            <p className="mt-2 text-sm leading-6 text-mute">
              {provider === "vercel"
                ? "POST https://ai-gateway.vercel.sh/v1/evaluate with model typesafe-ai/jev-1.16.0."
                : "POST https://api.typesafe.ai/v1/systemone with model jev-latest."}
            </p>
            <pre className="mono mt-4 overflow-x-auto whitespace-pre-wrap break-all rounded-lg bg-ink p-3 text-[12px] leading-6 sm:whitespace-pre sm:break-normal">
{`questions:
  risky-migration__q0
  risky-migration__q1
  risky-migration__q2
# one request, shared PR diff as state`}
            </pre>
          </div>
        </div>

        <div className="mt-4 grid grid-cols-1 gap-4 lg:grid-cols-[minmax(0,1.05fr)_minmax(0,0.95fr)]">
          <div className="panel min-w-0 rounded-2xl p-4 md:p-5">
            <div className="mb-4 flex flex-wrap gap-2">
              {JEV_SCENARIOS.map((item) => (
                <button
                  key={item.id}
                  type="button"
                  onClick={() => loadScenario(item.id)}
                  className={`rounded-md px-2.5 py-1.5 text-xs ${
                    scenarioId === item.id ? "tab-active" : "hairline text-mute"
                  }`}
                >
                  {item.name}
                </button>
              ))}
            </div>
            <p className="mb-4 text-sm text-mute">{scenario.summary}</p>

            <div className="space-y-4">
              {questions.map((q, index) => (
                <div key={q.id} className="min-w-0 rounded-xl border border-line p-3">
                  <div className="max-w-full text-sm leading-6 [overflow-wrap:anywhere]">{q.question}</div>
                  <div className="mt-3 grid gap-3 sm:grid-cols-2">
                    <label className="text-xs text-mute">
                      Weight {q.weight.toFixed(2)}
                      <input
                        type="range"
                        min={0.05}
                        max={0.9}
                        step={0.05}
                        value={q.weight}
                        onChange={(e) => {
                          const weight = Number(e.target.value);
                          setQuestions((prev) =>
                            prev.map((item, i) => (i === index ? { ...item, weight } : item)),
                          );
                        }}
                        className="mt-1 w-full"
                      />
                    </label>
                    <label className="text-xs text-mute">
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
                            prev.map((item, i) =>
                              i === index ? { ...item, probability } : item,
                            ),
                          );
                        }}
                        className="mt-1 w-full"
                      />
                    </label>
                  </div>
                  <label className="mt-3 flex items-center gap-2 text-xs text-mute">
                    <input
                      type="checkbox"
                      checked={q.invert}
                      onChange={(e) => {
                        const invert = e.target.checked;
                        setQuestions((prev) =>
                          prev.map((item, i) => (i === index ? { ...item, invert } : item)),
                        );
                      }}
                    />
                    invert: true · yes reduces risk
                    <span className="mono ml-auto text-paper">
                      value {(q.invert ? 1 - q.probability : q.probability).toFixed(2)}
                    </span>
                  </label>
                </div>
              ))}
            </div>

            <div className="mt-4 grid gap-3 sm:grid-cols-2">
              <label className="text-xs text-mute">
                Warn threshold {warn.toFixed(2)}
                <input
                  type="range"
                  min={0.2}
                  max={0.9}
                  step={0.01}
                  value={warn}
                  onChange={(e) => setWarn(Number(e.target.value))}
                  className="mt-1 w-full"
                />
              </label>
              <label className="text-xs text-mute">
                Fail threshold {fail.toFixed(2)}
                <input
                  type="range"
                  min={0.3}
                  max={0.95}
                  step={0.01}
                  value={fail}
                  onChange={(e) => setFail(Number(e.target.value))}
                  className="mt-1 w-full"
                />
              </label>
            </div>
          </div>

          <div className="space-y-4">
            <div className="panel rounded-2xl p-5">
              <div className="text-xs text-mute">Composite score</div>
              <div className="mt-2 flex items-end justify-between gap-3">
                <div className="text-5xl font-semibold tracking-tight">{score.toFixed(3)}</div>
                <div
                  className={`rounded-md px-2.5 py-1 text-sm font-medium ${
                    verdict === "fail"
                      ? "bg-fail text-ink"
                      : verdict === "warn"
                        ? "bg-warn text-ink"
                        : "bg-pass text-ink"
                  }`}
                >
                  {verdict}
                </div>
              </div>
              <div className="mt-4 h-2 overflow-hidden rounded-full bg-ink">
                <div
                  className={`h-full ${
                    verdict === "fail" ? "bg-fail" : verdict === "warn" ? "bg-warn" : "bg-pass"
                  }`}
                  style={{ width: `${Math.min(100, score * 100)}%` }}
                />
              </div>
              <p className="mono mt-3 text-[11px] leading-5 text-mute">
                score = sum(w_i * p_i) / sum(w_i)
              </p>
            </div>

            <div className="panel overflow-hidden rounded-2xl">
              <div className="border-b border-line px-4 py-2 text-xs text-mute">
                GitHub Actions annotation
              </div>
              <pre className="mono overflow-x-auto whitespace-pre-wrap break-all p-4 text-[12px] leading-6">{note}</pre>
            </div>

            <div className="panel overflow-hidden rounded-2xl">
              <div className="border-b border-line px-4 py-2 text-xs text-mute">--json</div>
              <pre className="mono max-h-[360px] overflow-auto p-4 text-[12px] leading-6">
                {json}
              </pre>
            </div>
          </div>
        </div>
      </div>
    </section>
  );
}
