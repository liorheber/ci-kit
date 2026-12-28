import { useState } from "react";
import { toolPrompts } from "../agents";
import { testCheckPath } from "../setupArchive";
import { stacks, testCheckCommands, testCheckWorkflow, type Stack } from "../testcheck";
import type { Method } from "../workflows";
import { CodeBlock } from "./CodeBlock";
import { CopyButton } from "./CopyButton";
import { Arrow } from "./Icons";
import { Picker } from "./Picker";
import { WorkflowFile } from "./WorkflowFile";

const stackItems = (Object.keys(stacks) as Stack[]).map((value) => ({ value, label: stacks[value].label }));

function TestCheckActions() {
  const [stack, setStack] = useState<Stack>("node");
  const [strict, setStrict] = useState(false);
  return (
    <div className="first-run workflow-start">
      <div className="quick-copy">
        <h3>Check new tests on pull requests</h3>
        <p>
          Runs each new or edited test on the old code, then three times on the new code.
          Findings show up in the job summary and on the changed lines.
        </p>
        <WorkflowFile path={testCheckPath} yaml={testCheckWorkflow(stack, strict)} ai={false} />
      </div>
      <div className="workflow-options">
        <h4>Your tests</h4>
        <div className="action-options">
          <div className="provider-field">
            <Picker label="Language" value={stack} onChange={setStack} items={stackItems} />
          </div>
          <p className="base-help" role="status">{stacks[stack].hint}</p>
          <label className="comment-choice">
            <input type="checkbox" checked={strict} onChange={(event) => setStrict(event.target.checked)} />
            Fail the job on findings
          </label>
          <p className="base-help">
            {strict ? "Fails if a test already passed, flakes, fails or doesn’t run." : "Findings only warn by default. Review a few pull requests before you turn this on."}
          </p>
        </div>
        <p className="base-help">This job runs project code. It has read-only access and no secrets.</p>
        <div className="setup-links">
          <a className="text-link" href="/docs/test-check#github-actions">Test Check guide <Arrow /></a>
        </div>
      </div>
    </div>
  );
}

export function TestCheckSetup({ method }: { method: Method }) {
  const [mode, setMode] = useState<keyof typeof testCheckCommands>("preview");
  if (method === "GitHub Actions") return <TestCheckActions />;
  const agent = method === "Coding agents";
  return (
    <div className="setup-grid">
      <div className="setup-steps">
        <h3>{agent ? "Check an agent’s tests" : "Check your new tests"}</h3>
        <p className="setup-direction">
          <a href="/docs/cli#install-locally">Install ci-kit</a> v0.6.0 or later and put it on PATH.{" "}
          {agent ? "Paste this prompt after your agent writes tests. It previews first and asks before running code."
            : "Commit your change and run the check from the project root. Your checkout stays as it is."}
        </p>
        {!agent && (
          <div className="action-options">
            <div className="provider-field">
              <Picker label="Command" value={mode} onChange={setMode} items={[
                { value: "preview", label: "Preview the tests" },
                { value: "run", label: "Run on both commits" },
                { value: "strict", label: "Fail on findings" },
              ]} />
            </div>
            <p className="base-help" role="status">{testCheckCommands[mode].hint}</p>
          </div>
        )}
        <div className="setup-links">
          {agent && <CopyButton label="Copy agent prompt" value={toolPrompts["test-check"]} />}
          <a className="text-link" href="/docs/test-check#read-a-result">Read a result <Arrow /></a>
        </div>
      </div>
      <div className="setup-output release-commands">
        <CodeBlock title={agent ? "Agent prompt" : "In your repository"} code={agent ? toolPrompts["test-check"] : testCheckCommands[mode].code} />
      </div>
    </div>
  );
}
