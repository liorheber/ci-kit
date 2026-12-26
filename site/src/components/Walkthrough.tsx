import { useEffect, useRef, useState } from "react";
import { Guide } from "./Guide";
import { Arrow, GitHub, ToolIcon } from "./Icons";
import "./walkthrough.css";

const checks = [
  {
    name: "pr-brief",
    task: "Summarize the PR",
    result: "Review checklist ready",
    detail: "2 files · 1 caller",
    status: "ready",
  },
  {
    name: "jev-lint",
    task: "Check added lines",
    result: "Remove the debug log",
    detail: "cart.ts · line 14",
    status: "error",
  },
  {
    name: "visual-diff",
    task: "Compare screenshots",
    result: "1 of 2 stories changed",
    detail: "Checkout",
    status: "error",
  },
] as const;

const narration = [
  "I’m Kit. Let’s review the results for PR #42. Pick any check to jump ahead.",
  "Checkout.tsx imports both files. That’s where I’d test the cart and button together.",
  "Line 14 now logs the whole cart. Your rule caught it without an API key.",
  "I checked two of 140 stories. Checkout turned green. The loading state still matches.",
  "Confirm the new color and remove the log. Next, let’s look at a separate CI failure.",
  "The registry was down. With AI on, the LLM and Jev agree on a retry. Local rules still decide whether it’s allowed.",
];
const lastStep = narration.length - 1;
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
        Refresh checkout <span>#42</span>
      </h3>
      <div className="walk-source mono">
        <div>Button.tsx</div>
        <div className="walk-deletion">− color="blue"</div>
        <div className="walk-addition">+ color="green"</div>
        <div>cart.ts</div>
        <div className="walk-addition">+ console.log(cart)</div>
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
        PR results <span>#42</span>
      </h3>
      <ul>
        {checks.map((check, i) => {
          const arrived = i < step;
          return (
            <li key={check.name} className={arrived ? check.status : ""}>
              <span aria-hidden="true">{arrived ? (check.status === "ready" ? "✓" : "×") : "···"}</span>
              <div>
                <strong>{arrived ? check.result : check.task}</strong>
                {arrived && check.name === "visual-diff" ? (
                  <span className="walk-swatches">
                    {check.detail} <i /> → <i />
                  </span>
                ) : arrived ? (
                  check.detail
                ) : i === step ? (
                  "Up next"
                ) : (
                  "In this tour"
                )}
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

function Failure() {
  return (
    <>
      <div className="walk-window walk-run">
        <h3>
          <GitHub /> Actions run <span>#412</span>
        </h3>
        <div className="walk-source mono">
          <div>$ npm ci</div>
          <div className="walk-host">GET registry.npmjs.org</div>
          <div className="walk-deletion">503 Service Unavailable</div>
        </div>
      </div>
      <Routes step={lastStep} />
      <a href="#ci-doctor" className="walk-doctor">
        <span className="mono">
          <ToolIcon name="ci-doctor" />
          ci-doctor
        </span>
        <span className="walk-layers">
          <span>
            <b>Rules</b> flag the 503
          </span>
          <span>
            <b>LLM</b> explains why
          </span>
          <span>
            <b>Jev</b> scores retry safety
          </span>
        </span>
      </a>
      <Routes step={lastStep} returning />
      <div className="walk-window walk-retry">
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
            <path d="M2 3v6h6M2 9a8 8 0 1 1 1 6" />
          </svg>
          Retry failed jobs
        </h3>
        <p>Outage · Jev retry score 96%</p>
        <div className="walk-memory">
          <strong>Repository memory</strong>
          <div aria-hidden="true">
            {["✓", "×", "✓", "✓", "✓"].map((result, i) => (
              <span key={i} className={result === "×" ? "walk-deletion" : "walk-addition"}>
                {result}
              </span>
            ))}
          </div>
          4 of 5 previous retries passed
        </div>
        <a className="text-link" href="#ci-doctor">
          Follow the investigation <Arrow />
        </a>
      </div>
    </>
  );
}

export function Walkthrough({ animated, suspended }: { animated: boolean; suspended: boolean }) {
  const container = useRef<HTMLDivElement>(null);
  const [visible, setVisible] = useState(false);
  const [step, setStep] = useState(0);
  const [auto, setAuto] = useState(true);
  const failure = step === lastStep;
  const playing = auto && !suspended && animated && !failure;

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
      <p className="lead">Follow a pull request through three checks or see CI Doctor investigate a failed run.</p>
      <div className="walk" ref={container} role="region" aria-label="ci-kit walkthrough">
        <div
          className="walk-stage"
          data-running={visible && animated && !suspended && (playing || failure)}
          data-step={step}
        >
          <Scenery />
          {failure ? (
            <Failure />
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
              mood={failure ? "working" : step === 0 ? "curious" : step === 1 ? "happy" : step <= 3 ? "alert" : "guide"}
              topic={failure ? "ci-doctor" : checks[step - 1]?.name}
              message={narration[step]}
            />
          </div>
          <div className="walk-controls" role="group" aria-label="Walkthrough playback">
            <button type="button" aria-label="Previous step" disabled={!step} onClick={() => jump(step - 1)}>
              <svg viewBox="0 0 20 20" aria-hidden="true">
                <path d="M13 4 7 10l6 6" />
              </svg>
            </button>
            <span aria-label={`Step ${step + 1} of ${narration.length}`}>
              {step + 1} / {narration.length}
            </span>
            <button type="button" aria-label="Next step" disabled={step === lastStep} onClick={() => jump(step + 1)}>
              <svg viewBox="0 0 20 20" aria-hidden="true">
                <path d="m7 4 6 6-6 6" />
              </svg>
            </button>
            {animated && (
              <button
                className="walk-play"
                type="button"
                onClick={() => {
                  if (step === lastStep) setStep(0);
                  setAuto(!playing);
                }}
              >
                <svg viewBox="0 0 20 20" aria-hidden="true">
                  {playing ? (
                    <path d="M7 4v12m6-12v12" strokeWidth="4" />
                  ) : step === lastStep ? (
                    <path d="M2 3v6h6M2 9a8 8 0 1 1 1 6" />
                  ) : (
                    <path d="M5 3v14l12-7z" fill="currentColor" />
                  )}
                </svg>
                {playing ? "Pause" : step === lastStep ? "Replay" : "Play"}
              </button>
            )}
          </div>
        </div>
      </div>
    </>
  );
}
