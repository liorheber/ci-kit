import { useRef, useState } from "react";
import { CodeBlock } from "./CodeBlock";
import { Guide } from "./Guide";
import { Peaks } from "./ToolScene";
import "./test-check-demo.css";

// Recorded with ci-kit test-check and Vitest on a two-commit sample.
const samples = [
  {
    tab: "Empty cart",
    code: "test('empty cart is free', () => {\n  expect(price(0)).toBe(0)\n})",
    before: "Passed",
    verdict: "Doesn’t check the change",
    summary: "It already passed before the discount.",
    old: "it should fail here",
    docs: false,
    next: "Test a $20 cart instead",
    message: "price(0) returned 0",
    note: "An empty cart costs $0 with or without the discount.",
    exit: "Exit 0 with a warning. Exit 1 with --strict.",
    tip: "It may still be worth keeping. Add a comment that says what it protects.",
  },
  {
    tab: "$20 cart",
    code: "test('$20 cart costs $18', () => {\n  expect(price(20)).toBe(18)\n})",
    before: "Failed",
    verdict: "Checks the change",
    summary: "It failed before the discount and passes now.",
    old: "as it should",
    docs: false,
    next: "See one the old code can’t run",
    message: "expected 20 to be 18",
    note: "Without the discount the cart still costs $20, so this test catches a missing discount.",
    exit: "Exit 0, also with --strict.",
    tip: "Check why it failed on the old code. A typo would fail there too.",
  },
  {
    tab: "Savings",
    code: "test('reports the savings', () => {\n  expect(discount(20)).toBe(2)\n})",
    before: "Can’t run",
    verdict: "Can’t compare",
    summary: "It uses code that didn’t exist yet.",
    old: "no discount() yet",
    docs: true,
    next: "What each result means",
    message: "discount is not a function",
    note: "The change adds discount(), so the old code has nothing to run. A failure there proves nothing.",
    exit: "Exit 0, also with --strict.",
    tip: "Try breaking discount() by hand. The test should notice.",
  },
] as const;

export function TestCheckDemo() {
  const [selected, select] = useState<(typeof samples)[number]>(samples[0]);
  const tabs = useRef<HTMLDivElement>(null);
  const { code, before, verdict, summary, message, old, docs, next, note, exit, tip } = selected;
  return (
    <div className="test-check-demo">
      <div className="demo-grid">
        <div className="demo-panel">
          <h3>Pick one of three new tests</h3>
          <p className="demo-hint">Sample change · 10% off every cart</p>
          <pre className="test-check-diff" aria-label="The change to price()"><del>- return total</del>{"\n"}<ins>+ return total * 0.9</ins></pre>
          <div className="demo-options segments" ref={tabs} role="group" aria-label="New test">
            {samples.map((item) => (
              <button key={item.tab} aria-pressed={item === selected} onClick={() => select(item)}>
                {item.tab}
              </button>
            ))}
          </div>
          <CodeBlock title="price.test.ts" code={code} />
        </div>
        <div className="demo-panel" aria-live="polite" aria-atomic="true">
          <h3 className="test-check-verdict" data-result={before}>{verdict}</h3>
          <p className="demo-hint">{summary}</p>
          <div className="test-check-sides" data-result={before}>
            <div>
              Old code
              <strong>{before}</strong>
              <span>{old}</span>
            </div>
            <div>
              New code
              <strong>Passed</strong>
              <span>in all 3 runs</span>
            </div>
          </div>
          <p className="test-check-message">On the old code<code>{message}</code></p>
          <p className="test-check-note">{note}</p>
          {docs ? <a className="test-check-try" href="/docs/test-check#read-a-result">{next}</a> : (
            <button className="test-check-try" onClick={() => {
              const index = (samples.findIndex((item) => item === selected) + 1) % samples.length;
              select(samples[index]);
              tabs.current?.querySelectorAll("button")[index].focus({ preventScroll: true });
            }}>{next}</button>
          )}
        </div>
        <Peaks before={before} />
      </div>
      <details className="test-check-detail">
        <summary>How does this affect CI?</summary>
        <p role="status">{exit}</p>
        <p>
          The check runs project code, so keep it in a <a href="/docs/test-check#github-actions">read-only job without secrets</a>.
          It repeats each test on the new code to catch flaky ones.
        </p>
        <CodeBlock title="Preview" code="ci-kit test-check --dry-run --base origin/main" />
      </details>
      <Guide topic="test-check" mood={before === "Failed" ? "happy" : before === "Passed" ? "alert" : "curious"} message={tip} />
    </div>
  );
}
