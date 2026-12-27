import { Garden } from "./ToolScene";
import { useState } from "react";
import { Guide } from "./Guide";
import "./lint-demo.css";
import report from "../checkout-lint.json";

const [log, pair] = report.findings;
const testPath = (
  <code>
    src/checkout/
    <wbr />
    price.test.ts
  </code>
);

function PriceSource({ removed, updated }: { removed: boolean; updated: boolean }) {
  const lines = [
    "export function price(total: number) {",
    ...(removed ? [] : ["  console.log(total)"]),
    "  return total * 0.9",
    "}",
  ];

  return (
    <div className="lint-source mono">
      <div>{log.file}</div>
      <ol>
        {lines.map((line, index) => (
          <li key={line} className={!removed && index === 1 ? "lint-highlight" : undefined}>
            <span aria-hidden="true">{index + 1}</span>
            <code>{line}</code>
          </li>
        ))}
      </ol>
      <div>
        price.test.ts <span>{updated ? "Updated" : "Unchanged"}</span>
      </div>
    </div>
  );
}

export function LintDemo() {
  const [removed, setRemoved] = useState(false);
  const [updated, setUpdated] = useState(false);
  const errors = Number(!removed) + Number(!updated);
  const tip = !errors
    ? "Commit both changes and rerun lint. Then run the tests to confirm that only loyalty members get the discount."
    : removed
      ? "Update the test for both members and guests. The pair rule checks that the file changed. It can’t tell if the assertions are right."
      : updated
        ? "The pair rule passed. Remove the debug log to clear the last error, then check whether guests still pay full price."
        : "Open --explain and try “Update test”. The pair rule passes and names the changed test file as its witness.";

  return (
    <>
      <div className="demo-grid lint-demo">
        <div className="demo-panel">
          <h3>10% loyalty discount</h3>
          <p className="demo-hint">Sample PR · {updated ? "2 changed files" : "1 changed file"}</p>
          <PriceSource removed={removed} updated={updated} />
          <fieldset>
            <legend>Simulate fixes</legend>
            <div className="lint-fixes">
              <label>
                <input type="checkbox" checked={removed} onChange={(event) => setRemoved(event.target.checked)} />
                Remove log
              </label>
              <label>
                <input type="checkbox" checked={updated} onChange={(event) => setUpdated(event.target.checked)} />
                Update test
              </label>
            </div>
          </fieldset>
        </div>
        <div className="demo-panel">
          <div className="lint-verdict" role="status">
            <h3>Lint {errors ? "failed" : "passed"}</h3>
            <strong data-pass={!errors}>
              {errors} {errors === 1 ? "error" : "errors"} · Exit {errors ? 1 : 0}
            </strong>
          </div>
          <p className="demo-hint">2 local rules ran · 1 skipped · No model calls</p>
          <ul className="lint-checks">
            <li data-pass={removed}>
              <span aria-hidden="true">{removed ? "✓" : "×"}</span>
              <div>
                <strong>{removed ? "Debug log removed" : "Debug log on line 2"}</strong>
                <p>
                  {removed ? (
                    <>
                      No added lines call <code>console.log</code>.
                    </>
                  ) : (
                    <>
                      Remove <code>console.log(total)</code> before shipping checkout.
                    </>
                  )}
                </p>
              </div>
            </li>
            <li data-pass={updated}>
              <span aria-hidden="true">{updated ? "✓" : "×"}</span>
              <div>
                <strong>{updated ? "Test file updated" : "Missing test update"}</strong>
                <p>
                  {updated ? "The change includes " : "Cover the new price in "}
                  <code>price.test.ts</code>.
                </p>
              </div>
            </li>
          </ul>
          <div className="lint-coverage" aria-label="Rule summary">
            <span data-pass={errors ? false : undefined}>{errors} matched</span>
            <span data-pass={errors < 2 ? true : undefined}>{2 - errors} passed</span>
            <span>1 skipped</span>
          </div>
          <details>
            <summary>
              Rule coverage <code>--explain</code>
            </summary>
            <dl>
              <dt>
                <code>{log.rule_id}</code>
                <strong data-pass={removed}>{removed ? "pass" : "matched"}</strong>
              </dt>
              <dd>Forbidden pattern · {removed ? "No added log calls" : log.evidence}</dd>
              <dt>
                <code>{pair.rule_id}</code>
                <strong data-pass={updated}>{updated ? "pass" : "matched"}</strong>
              </dt>
              <dd>
                Pair · {updated ? "Witness" : "Missing companion change"} · {testPath}
              </dd>
              <dt>
                <code>auth-tests</code>
                <strong>skipped</strong>
              </dt>
              <dd>
                Pair · Out of scope. No files changed under <code>src/auth/</code>.
              </dd>
            </dl>
          </details>
        </div>
        <Garden removed={removed} updated={updated} />
      </div>
      <Guide topic="lint" message={tip} mood={errors ? "alert" : "happy"} />
    </>
  );
}
