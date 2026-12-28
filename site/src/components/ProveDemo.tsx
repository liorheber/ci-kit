import { useState } from "react";
import { checkoutCall, proveGuide } from "../prove";
import { CodeBlock } from "./CodeBlock";
import { Guide } from "./Guide";
import { Market } from "./ToolScene";
import "./prove-demo.css";

const calls = [
  { total: 20, result: 18, note: "The unchanged test expects $20. The discount cuts $2 from this cart." },
  { total: 60, result: 54, note: "The $6 difference matches the price drop in the Visual Diff example." },
  { total: 0, result: 0, note: "Both versions return zero for an empty cart. Try a nonzero total." },
];

export function ProveDemo() {
  const [call, select] = useState(calls[0]);
  const { total, result, note } = call;
  const changed = total !== result;
  return (
    <div className="prove-demo">
      <div className="demo-grid">
        <div className="demo-panel">
          <h3>Choose a checkout call</h3>
          <p className="demo-hint">Sample results · src/checkout/price.ts</p>
          <div className="demo-options segments" role="group" aria-label="Checkout call">
            {calls.map((item) => (
              <button key={item.total} aria-pressed={call === item} onClick={() => select(item)}>
                <code>price({item.total})</code>
              </button>
            ))}
          </div>
          <CodeBlock title="choices.jsonl" code={checkoutCall(total)} />
        </div>
        <div className="demo-panel" aria-live="polite" aria-atomic="true">
          <h3>{changed ? "Confirmed change" : "No change for this call"}</h3>
          <div className="prove-results">
            <div>Base<strong>${total}</strong><code>return total</code></div>
            <div>Head<strong>${result}</strong><code>return total * 0.9</code></div>
          </div>
          <p>{note}</p>
        </div>
        <Market />
      </div>
      <details className="prove-replay">
        <summary>Reproduce this comparison</summary>
        <p>
          Use the <a href={proveGuide + "#replay-a-checkout-change"}>two sample commits</a> and ci-kit v0.5.0 or later.
          Save the selected call as <code>choices.jsonl</code>. Only use <code>--trust</code> for reviewed local code.
        </p>
        <CodeBlock title="Sample checkout only" code={`ci-kit prove --trust --base HEAD^ \\
  --chosen choices.jsonl \\
  --recorded-only --json > prove.json || test "$?" = 1
jq -r '.changes[].replay' prove.json`} />
        <p>For each change, jq prints a command pinned to both commits. Verify it before replaying the call.</p>
      </details>
      <details className="prove-replay">
        <summary>Require this result in CI</summary>
        <p aria-live="polite">
          {changed
            ? `Blocked · exit 1. The base expects $${total}. The PR returns $${result}.`
            : "Passed · exit 0. Both revisions return $0 for this call."}
        </p>
        <CodeBlock title=".ci/prove.jsonl" code={JSON.stringify({
          path: "src/checkout/price.ts", function: "price", args: [total],
          expect: { kind: "return", value: total },
        })} />
        <p>
          Commit the reviewed call on the base branch first. The <a href="/docs/prove#require-reviewed-calls">required check</a> reads it
          from that commit even if the PR deletes the file. A call it cannot verify fails with exit 2.
        </p>
      </details>
      <Guide topic="prove" mood={changed ? "curious" : "guide"} message={changed
        ? "This function takes a total. Where does the cart check membership?"
        : "An unchanged result only covers the call you tried. There’s no replay command for a match."} />
    </div>
  );
}
