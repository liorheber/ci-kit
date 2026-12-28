import { Railway } from "./ToolScene";
import { useState } from "react";
import { CodeBlock } from "./CodeBlock";
import { Guide } from "./Guide";
import { Arrow } from "./Icons";
import "./brief-demo.css";

import report from "../checkout-brief.json";

const {
  review_plan: [target],
  checklist,
  intent,
  risks: [risk],
  commits: [{ subject: commit }],
} = report.brief;
const [caller] = target.callers;
const [test] = target.tests;

const stops = [
  {
    file: target,
    label: "Price change",
    source: ["export function price(total: number) {", "  console.log(total)", "  return total * 0.9", "}"],
    question: "Which customers should pay $18?",
    prompt:
      "Line 3 discounts every $20 total. The unchanged test expects price(20) → 20. Check whether the cart verifies membership.",
    action: "Follow the caller",
    tip: "PR Brief shows up to three review targets. Only price.ts changed here. The other files are clues. PR Brief never runs tests.",
  },
  {
    file: caller,
    label: "Caller",
    source: ['import {price} from "./price"; export const total = price(20)'],
    question: "Where is membership checked?",
    prompt:
      "The cart passes only the total. Trace the path for a guest and a loyalty member. Could both reach this call?",
    action: "Inspect the test",
    tip: "An import points to a possible caller. Read the surrounding code before deciding where the eligibility check belongs.",
  },
  {
    file: test,
    label: "Unchanged test",
    source: ['import {price} from "./price"; it("calculates", () => expect(price(20)).toBe(20))'],
    question: "Should the old expectation change?",
    prompt:
      "Keep a $20 case for guests. Add an $18 case for members, check fractional-cent rounding and run the checkout tests yourself.",
    action: "Revisit the change",
    tip: "This assertion comes from the test file. PR Brief didn’t run it. Expand the checklist and copy your progress as Markdown.",
  },
];

function markdown(checked: string[]) {
  return report.brief.markdown.replace(/^- \[ \] (.+)$/gm, (row, question) =>
    checked.includes(question) ? "- [x] " + question : row,
  );
}

const json = JSON.stringify(report, null, 2);

function ReviewDetails() {
  const [checked, setChecked] = useState<string[]>([]);
  const [format, setFormat] = useState<"Markdown" | "JSON">("Markdown");
  return (
    <details className="brief-details">
      <summary>Why / How and checklist {checked.length > 0 && `(${checked.length}/${checklist.length})`}</summary>
      <div className="brief-context">
        <div>
          <h4>Why this happened</h4>
          <p>{intent}</p>
          <h4>How it’s happening</h4>
          <p>
            Feature · <code>HEAD</code> into <code>main</code>
          </p>
          <p>
            Commit <code>{report.head.slice(0, 7)}</code> · {commit}
          </p>
          <h4>Blast radius</h4>
          <p>
            One modified file in <code>src/checkout</code>. Two importers, <code>cart.ts</code> and{" "}
            <code>price.test.ts</code>, are unchanged.
          </p>
          <h4>Key risk areas</h4>
          <p>{risk}</p>
        </div>
        <div>
          <h4>Review checklist</h4>
          {checklist.map((item) => (
            <label key={item}>
              <input
                type="checkbox"
                checked={checked.includes(item)}
                onChange={(event) =>
                  setChecked(
                    event.target.checked ? [...checked, item] : checked.filter((question) => question !== item),
                  )
                }
              />
              <span>{item}</span>
            </label>
          ))}
        </div>
      </div>
      <div className="demo-options segments" role="group" aria-label="Brief format">
        {(["Markdown", "JSON"] as const).map((item) => (
          <button key={item} aria-pressed={format === item} onClick={() => setFormat(item)}>
            {item}
          </button>
        ))}
      </div>
      {format === "Markdown" ? (
        <CodeBlock title="pr-brief.md · Your checklist" code={markdown(checked)} />
      ) : (
        <CodeBlock title="pr-brief.json · Sample report" code={json} />
      )}
    </details>
  );
}

export function PrBriefDemo({ compact = false }: { compact?: boolean }) {
  const [index, setIndex] = useState(0);
  const stop = stops[index];
  const { file } = stop;
  return (
    <div className="brief-demo">
      <div className="demo-grid">
        <div className="demo-panel">
          {!compact && <h3>10% loyalty discount</h3>}
          <p className="demo-hint">Sample PR · 1 changed file · 1 likely test gap</p>
          <div className="brief-files choice-list" role="group" aria-label="Inspect the review target and related files">
            {stops.map((item, i) => (
              <button key={item.file.path} aria-pressed={i === index} onClick={() => setIndex(i)}>
                <span className="mono" aria-hidden="true">
                  {i + 1}
                </span>
                <span>
                  {item.label}
                  <code>
                    {item.file.path.split("/").pop()}:{item.file.line}
                  </code>
                </span>
                <Arrow />
              </button>
            ))}
          </div>
        </div>
        <div className="demo-panel brief-inspect">
          <div className="brief-code">
            <div className="mono">
              {file.path}:{file.line}
            </div>
            <pre>
              {stop.source.map((line, i) => (
                <code key={line} data-active={file.line === i + 1}>
                  <span aria-hidden="true">{i + 1}</span>
                  {line}
                </code>
              ))}
            </pre>
          </div>
          <div aria-live="polite" aria-atomic="true">
            <h3>{stop.question}</h3>
            <p>{stop.prompt}</p>
          </div>
          <button className="button compact primary brief-next" onClick={() => setIndex((index + 1) % stops.length)}>
            {stop.action} <Arrow />
          </button>
        </div>
        <Railway stop={index} />
      </div>
      <ReviewDetails />
      <Guide topic="pr-brief" message={stop.tip} mood={index === 0 ? "curious" : "guide"} />
    </div>
  );
}
