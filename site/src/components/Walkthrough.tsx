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
    <svg
      className="walk-scenery"
      aria-hidden="true"
      viewBox="0 0 400 120"
      preserveAspectRatio="none"
      shapeRendering="crispEdges"
    >
      <defs>
        <g id="walk-cloud">
          <path fill="#fff" d="M0 10h4V7h5V5h4V2h3V0h8v2h4v3h4v2h6v3h4v2H0z" />
          <path fill="#ddf6ff" d="M5 10h6V8h4v2h9V7h3v3h5V9h5v3H5z" />
        </g>
        <g id="walk-pine">
          <path fill="#349a9a" d="M5 0h1v3h1v3h1v2H7v2h2v3H8v2h2v2h1v2H0v-2h1v-2h2v-2H2v-3h2V8H3V6h1V3h1z" />
          <path fill="#60c5ab" d="M5 2h1v4H5v2H4V5h1zm0 7h1v2H5v2H3v-2h2zm0 5h1v2H5v1H3v2H1v-2h2v-2h2z" />
        </g>
      </defs>
      <use href="#walk-cloud" x="18" y="12" />
      <use href="#walk-cloud" x="110" y="28" />
      <use href="#walk-cloud" x="285" y="7" />
      <use href="#walk-cloud" x="366" y="25" />
      <path
        fill="#addff3"
        d="M0 81h8v3h8v4h9v3h24v3h9v-3h9v-3h5v-3h10v-3h5v3h8v3h8v3h12v3h8v3h18v2h30v-2h18v-3h12v-3h8v-3h9v-3h10v3h9v3h12v3h26v-3h16v-3h22v-3h6v-3h6v-3h8v3h9v3h8v3h24v-3h9v-3h6v-3h7v-3h9v44H0z"
      />
      <path
        fill="#7ecfda"
        d="M0 90h12v3h12v3h14v2h22v3h16v-2h23v-2h8v-2h13v2h7v2h11v3h22v2h32v2h21v-2h21v-3h18v-3h9v-2h9v-3h9v3h12v2h14v3h20v-3h30v-3h18v-3h11v-3h8v-3h8v34H0z"
      />
      <path
        fill="#57b6bb"
        d="M0 98h16v3h16v2h20v2h31v2h19v-2h13v-2h14v-2h7v2h9v3h9v2h18v2h34v2h38v-2h16v-3h14v-2h7v-2h5v-2h9v2h10v2h16v2h22v-2h23v-3h18v-2h7v-2h9v22H0z"
      />
      {[
        [-4, 85],
        [5, 94],
        [17, 98],
        [41, 99],
        [103, 97],
        [112, 92],
        [128, 98],
        [256, 95],
        [269, 99],
        [351, 96],
        [367, 90],
        [381, 94],
        [391, 85],
      ].map(([x, y]) => (
        <use key={x} href="#walk-pine" x={x} y={y} />
      ))}
      <path
        fill="#208b81"
        d="M0 103h16v3h18v2h28v2h24v-2h37v2h29v2h20v2h29v2h32v-2h24v-2h26v-2h30v2h29v-2h17v-3h29v-3h12v16H0z"
      />
      <path
        fill="#78ce66"
        d="M0 105h10v2h16v2h22v2h22v2h22v-1h34v2h22v2h25v2h60v-1h19v-1h31v-2h23v2h27v-2h28v-3h23v-2h9v-2h7v13H0z"
      />
      <path
        fill="#b7e976"
        d="M1 106h7v1H1zm11 2h10v1H12zm21 2h4v1h-4zm15 2h13v1H48zm49 1h16v1H97zm35 2h8v1h-8zm110 3h8v1h-8zm44-3h18v1h-18zm52 0h11v1h-11zm27-3h15v1h-15zm22-2h5v1h-5z"
      />
    </svg>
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
  const [auto, setAuto] = useState(true);
  const [ai, setAi] = useState(false);
  const [history, setHistory] = useState(true);
  const failure = step === lastStep;
  const playing = auto && !suspended && animated && step < lastStep - 1;

  useEffect(() => {
    const reducedMotion = window.matchMedia(motionQuery);
    // Start with identical server and browser markup. Reduced motion requires explicit play.
    const update = () => {
      if (reducedMotion.matches) setAuto(false);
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
    setAuto(false);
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
                    setAuto(!playing);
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
