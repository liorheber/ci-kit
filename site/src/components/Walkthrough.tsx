import { useEffect, useRef, useState } from "react";
import { Guide } from "./Guide";
import { HistoryPreview, sampleRun } from "./DoctorMemory";
import { cases } from "./doctor-cases";
import { Arrow, GitHub, ToolIcon } from "./Icons";
import "./walkthrough.css";

const checks = [
  {
    name: "pr-brief",
    task: "Find the risky line",
    result: "Everyone gets 10% off",
    detail: "price.ts · line 3",
    status: "ready",
  },
  {
    name: "lint",
    task: "Check the rules",
    result: "Debug log, stale test",
    detail: "price.ts · line 2",
    status: "error",
  },
  {
    name: "visual-diff",
    task: "Compare screenshots",
    result: "Button moved right",
    detail: "36 px · $60 → $54",
    status: "error",
  },
] as const;

const narration = [
  "A new discount takes 10% off every order. Should guests get it too?",
  "The test expects $20. The cart now charges $18, even for guests.",
  "Line 2 logs the total. Remove it and cover both members and guests in price.test.ts.",
  "The total dropped to $54. Did you mean to move the checkout button 36 pixels too?",
  "Before merging, check who gets the discount, update the tests and restore the button position.",
];
const reviewMoods = ["curious", "happy", "alert", "alert", "guide"] as const;
const lastStep = narration.length;
const motionQuery = "(prefers-reduced-motion: reduce)";

function Scenery() {
  return (
    <div className="walk-scenery" aria-hidden="true">
      {/* The sky and the valley use different parts of one panorama. */}
      <div className="walk-clouds" />
      <svg className="walk-river" viewBox="0 0 2183 720" fill="white" shapeRendering="crispEdges">
        {/* Reflections follow the bends of the river in the artwork. */}
        <path d="M1258 533h18v4h-18zm-152 38h22v4h-22zm21 54h40v5h-40zm-192 63h29v5h-29z" />
        <path d="M1171 547h25v4h-25zm-110 40h26v5h-26zm130 42h32v5h-32zm-161 35h27v5h-27z" />
        <path d="M1213 539h17v4h-17zm-104 62h32v4h-32zm43 42h22v5h-22zm-142 56h44v6h-44z" />
      </svg>
      <div className="walk-flock">
        {[0, 1, 2].map((bird) => (
          <svg key={bird} width="20" height="12" viewBox="0 0 10 6" fill="currentColor" shapeRendering="crispEdges">
            <path d="M0 0h2v1h1v1h1v1h2V2h1V1h1V0h2v1H9v1H8v1H7v1H6v1H4V4H3V3H2V2H1V1H0z" />
            <path d="M0 2h4v1h2V2h4v1H7v1H6v1H4V4H3V3H0z" />
            <path d="M0 5h1V4h1V3h1V2h4v1h1v1h1v1h1v1H8V5H7V4H6V3H4v1H3v1H2v1H0z" />
          </svg>
        ))}
      </div>
    </div>
  );
}

function Diff() {
  return (
    <div className="walk-window walk-diff">
      <h3>
        <svg
          width="19"
          height="19"
          viewBox="0 0 20 20"
          fill="none"
          stroke="currentColor"
          strokeWidth="2"
          aria-hidden="true"
        >
          <circle cx="4" cy="4" r="2" />
          <circle cx="4" cy="16" r="2" />
          <circle cx="16" cy="16" r="2" />
          <path d="M4 6v8m12 0V7a3 3 0 0 0-3-3H9m3-3L9 4l3 3" />
        </svg>
        Loyalty discount <span>PR</span>
      </h3>
      <div className="walk-source mono">
        <div>src/checkout/price.ts</div>
        <div className="walk-deletion">− return total</div>
        <div className="walk-addition">+ console.log(total)</div>
        <div className="walk-addition">+ return total * 0.9</div>
        <div>price.test.ts · unchanged</div>
      </div>
    </div>
  );
}

function Review({ step }: { step: number }) {
  return (
    <div className="walk-window walk-review">
      <h3>
        <svg
          aria-hidden="true"
          width="18"
          height="18"
          viewBox="0 0 20 20"
          fill="none"
          stroke="currentColor"
          strokeWidth="1.8"
        >
          <path d="M4 2h12q2 0 2 2v9q0 2-2 2H8l-5 3v-3q-1 0-1-2V4q0-2 2-2Z" />
          <path d="M6 7h8m-8 4h5" />
        </svg>
        PR results <span>Sample</span>
      </h3>
      <ul>
        {checks.map((check, i) => {
          const arrived = i < step;
          return (
            <li key={check.name} className={arrived ? check.status : ""}>
              <span aria-hidden="true">{arrived ? (check.status === "ready" ? "✓" : "×") : "···"}</span>
              <div>
                <strong>{arrived ? check.result : check.task}</strong>
                {arrived ? check.detail : check.name}
              </div>
              {arrived && (
                <a href={"#" + check.name} aria-label={"Try " + check.name}>
                  <Arrow />
                </a>
              )}
            </li>
          );
        })}
      </ul>
    </div>
  );
}

// PR checks run in parallel. A failed run takes a single path through ci-doctor.
function Routes({ step, returning = false }: { step: number; returning?: boolean }) {
  const paths = step === lastStep ? ["M0 150H100"] : ["M0 150H35V50H100", "M0 150H100", "M0 150H35V250H100"];
  const active = step === lastStep ? paths[0] : paths[step - 1];
  return (
    <div className={returning ? "walk-route return" : "walk-route"} aria-hidden="true">
      <svg viewBox="0 0 100 300" preserveAspectRatio="none">
        {paths.map((d) => (
          <path d={d} key={d} />
        ))}
        {active && (
          <g key={step} className="current">
            <path d={active} />
            <path d={active} className="walk-packet" pathLength="100" />
          </g>
        )}
        {!step && !returning && paths.map((d) => <path key={d} d={d} className="walk-packet" pathLength="100" />)}
      </svg>
    </div>
  );
}

// Compare the recurring example against the same log without the prior incidents.
const recurring = cases.find((sample) => sample.id === "recurring")!;

function explainFailure(history: boolean, ai: boolean) {
  if (!history)
    return ai
      ? "AI favors a retry. Turn on run history to see what the log left out."
      : "A retry might work. Turn on run history to check what happened last time.";
  return ai
    ? "Two failed retries and no passes block another automatic retry. AI can’t override that rule."
    : "Turn off run history. Would you retry if you only saw the log?";
}

function Failure({
  ai,
  history,
  toggleAI,
  toggleHistory,
}: {
  ai: boolean;
  history: boolean;
  toggleAI: () => void;
  toggleHistory: () => void;
}) {
  return (
    <>
      <div className="walk-window walk-run">
        <h3>
          <GitHub /> Sample run <span>#{sampleRun(recurring.id)}</span>
        </h3>
        <div className="walk-source mono">
          <div>{recurring.job}</div>
          <div className="walk-host">$ docker pull …</div>
          <div className="walk-deletion">Connection reset by peer</div>
        </div>
      </div>
      <Routes step={lastStep} />
      <div className="walk-doctor">
        <span className="mono">
          <ToolIcon name="ci-doctor" />
          ci-doctor
        </span>
        <div className="walk-layers">
          <button role="switch" aria-checked={history} onClick={toggleHistory}>
            Run history <span aria-hidden="true" />
          </button>
          <button role="switch" aria-checked={ai} onClick={toggleAI}>
            AI review <span aria-hidden="true" />
          </button>
        </div>
      </div>
      <Routes key={`${history}-${ai}`} step={lastStep} returning />
      <div className="walk-window walk-retry" data-review={history}>
        <div aria-live="polite" aria-atomic="true">
          <h3>
            <svg
              width="18"
              height="18"
              viewBox="0 0 20 20"
              fill="none"
              stroke="currentColor"
              strokeWidth="2"
              aria-hidden="true"
            >
              {history ? (
                <>
                  <circle cx="8" cy="8" r="6" />
                  <path d="M12 12l6 6" />
                </>
              ) : (
                <path d="M2 3v6h6M2 9a8 8 0 1 1 1 6" />
              )}
            </svg>
            {history ? "Ask for review" : "Retry failed jobs"}
          </h3>
          <div className="walk-memory">
            {history && <HistoryPreview scenario="recurring" />}
            {history ? "Both retries failed" : "Possible network glitch"}
          </div>
          {ai && <p className="walk-score">AI retry score · {history ? recurring.retry : 92}/100</p>}
        </div>
        <a className="text-link" href="#ci-doctor/recurring">
          View full case <Arrow />
        </a>
      </div>
    </>
  );
}

export function Walkthrough({
  animated,
  suspended,
  startWithFailure,
}: {
  animated: boolean;
  suspended: boolean;
  startWithFailure: boolean;
}) {
  const container = useRef<HTMLDivElement>(null);
  const [visible, setVisible] = useState(false);
  const [step, setStep] = useState(startWithFailure ? lastStep : 0);
  const [playback, setPlayback] = useState<"auto" | "manual" | "paused">("auto");
  const [ai, setAi] = useState(false);
  const [history, setHistory] = useState(true);
  const failure = step === lastStep;
  const playing = playback === "auto" && !suspended && animated && step < lastStep - 1;

  useEffect(() => {
    const reducedMotion = window.matchMedia(motionQuery);
    // Start with identical server and browser markup. Reduced motion requires explicit play.
    const update = () => {
      if (reducedMotion.matches) setPlayback("manual");
    };
    update();
    reducedMotion.addEventListener("change", update);
    const observer = new IntersectionObserver(([entry]) => setVisible(entry.intersectionRatio >= 0.38), {
      threshold: 0.38,
    });
    observer.observe(container.current!);
    return () => {
      reducedMotion.removeEventListener("change", update);
      observer.disconnect();
    };
  }, []);

  useEffect(() => {
    if (!playing || !visible) return;
    const timer = window.setTimeout(() => setStep(step + 1), 5200);
    return () => window.clearTimeout(timer);
  }, [playing, visible, step]);

  function jump(next: number) {
    setPlayback("manual");
    setStep(next);
  }

  return (
    <>
      <div className="walk-intro">
        <h2>How it works</h2>
        <div className="walk-stories" role="group" aria-label="Choose a walkthrough">
          <button type="button" aria-pressed={!failure} onClick={() => jump(0)}>
            <ToolIcon name="pr-brief" /> PR review
          </button>
          <button type="button" aria-pressed={failure} onClick={() => jump(lastStep)}>
            <ToolIcon name="ci-doctor" /> CI failure
          </button>
        </div>
      </div>
      <div className="walk" ref={container} role="region" aria-label="ci-kit walkthrough">
        <div
          className="walk-stage"
          data-scenery={visible && animated && !suspended && playback !== "paused"}
          data-running={visible && animated && !suspended && (playing || failure)}
          data-step={step}
        >
          <Scenery />
          {failure ? (
            <Failure ai={ai} history={history} toggleAI={() => setAi(!ai)} toggleHistory={() => setHistory(!history)} />
          ) : (
            <>
              <Diff />
              <Routes step={step} />
              <div className="walk-checks" role="group" aria-label="Inspect a check">
                {checks.map(({ name }, i) => (
                  <button
                    key={name}
                    className="mono"
                    data-tool={name}
                    type="button"
                    onClick={() => jump(i + 1)}
                    aria-pressed={step === i + 1}
                  >
                    <ToolIcon name={name} />
                    {name}
                  </button>
                ))}
              </div>
              <Routes step={step} returning />
              <Review step={step} />
            </>
          )}
        </div>
        <div className="walk-bottom">
          <div aria-live={playing ? "off" : "polite"} aria-atomic="true">
            <Guide
              mood={failure ? (history ? "alert" : "working") : reviewMoods[step]}
              topic={failure ? "ci-doctor" : checks[step - 1]?.name}
              message={failure ? explainFailure(history, ai) : narration[step]}
            />
          </div>
          {failure ? (
            <a className="walk-agents text-link" href="#start/ci-doctor">
              Set up CI Doctor <Arrow direction="down" />
            </a>
          ) : (
            <div className="walk-controls" role="group" aria-label="Walkthrough playback">
              <button type="button" aria-label="Previous step" disabled={!step} onClick={() => jump(step - 1)}>
                <svg viewBox="0 0 20 20" aria-hidden="true">
                  <path d="M13 4 7 10l6 6" />
                </svg>
              </button>
              <span aria-label={`Step ${step + 1} of ${lastStep}`}>
                {step + 1} / {lastStep}
              </span>
              <button
                type="button"
                aria-label="Next step"
                disabled={step === lastStep - 1}
                onClick={() => jump(step + 1)}
              >
                <svg viewBox="0 0 20 20" aria-hidden="true">
                  <path d="m7 4 6 6-6 6" />
                </svg>
              </button>
              {animated && (
                <button
                  className="walk-play"
                  type="button"
                  onClick={() => {
                    if (step === lastStep - 1) setStep(0);
                    setPlayback(playing ? "paused" : "auto");
                  }}
                >
                  <svg viewBox="0 0 20 20" aria-hidden="true">
                    {playing ? (
                      <path d="M7 4v12m6-12v12" strokeWidth="4" />
                    ) : step === lastStep - 1 ? (
                      <path d="M2 3v6h6M2 9a8 8 0 1 1 1 6" />
                    ) : (
                      <path d="M5 3v14l12-7z" fill="currentColor" />
                    )}
                  </svg>
                  {playing ? "Pause" : step === lastStep - 1 ? "Replay" : "Play"}
                </button>
              )}
            </div>
          )}
        </div>
      </div>
    </>
  );
}
