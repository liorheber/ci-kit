import { useState } from "react";
import { toolPrompts } from "../agents";
import { REPO } from "../data";
import { sourceInstall } from "../onboarding";
import { proveCommands, proveWorkflow } from "../prove";
import { provePath } from "../setupArchive";
import type { Method } from "../workflows";
import { CodeBlock } from "./CodeBlock";
import { CopyButton } from "./CopyButton";
import { Arrow } from "./Icons";
import { Picker } from "./Picker";
import { WorkflowFile } from "./WorkflowFile";

function ProveActions() {
  const [discover, setDiscover] = useState(false);
  return (
    <div className="first-run workflow-start">
      <div className="quick-copy">
        <h3>Protect reviewed calls on pull requests</h3>
        <p>
          Commit <a href="/docs/prove#require-reviewed-calls">.ci/prove.jsonl</a> on the base branch first.
          The job fails if a required result changes or Prove can’t verify it. Fork and Dependabot PRs skip this job.
        </p>
        <WorkflowFile path={provePath} yaml={proveWorkflow(discover)} ai={false} />
      </div>
      <div className="workflow-options">
        <h4>Use a separate runner</h4>
        <p>
          Prepare a disposable Linux runner labeled <code>ephemeral-prove</code> without secrets.
          Install Go 1.22.2+, Bash, Docker and jq. Set the repository variable <code>PROVE_RUNTIME_ID</code> to
          the full ID of the <a href={REPO + "/blob/main/scripts/prove-runtime/README.md"}>local runtime image</a>.
        </p>
        <div className="action-options">
          <label className="comment-choice">
            <input type="checkbox" checked={discover} onChange={(event) => setDiscover(event.target.checked)} />
            Include automatic discovery
          </label>
          <p role="status">
            {discover
              ? "Other differences and incomplete discovery can also fail the job."
              : "Only the reviewed calls in the base commit are required."}
          </p>
        </div>
        <div className="setup-links">
          <a className="text-link" href="/docs/prove#github-actions">Prove guide <Arrow /></a>
        </div>
      </div>
    </div>
  );
}

export function ProveSetup({ method }: { method: Method }) {
  const [mode, setMode] = useState<keyof typeof proveCommands>("preview");
  if (method === "GitHub Actions") return <ProveActions />;
  const agent = method === "Coding agents";
  return (
    <div className="setup-grid">
      <div className="setup-steps">
        <h3>{agent ? "Plan a comparison with an agent" : "Compare two commits"}</h3>
        <p className="setup-direction">
          Build from a trusted <a href={REPO}>ci-kit checkout</a> with Go 1.22.2 or later. Put the binary on PATH.{" "}
          {agent
            ? "Paste the prompt into your agent to identify changed functions and suggest inputs without running project code."
            : "In your repository, replace origin/main with the base you want to check."}
        </p>
        {!agent && (
          <div className="action-options">
            <div className="provider-field">
              <Picker label="Comparison" value={mode} onChange={setMode} items={[
                { value: "preview", label: "Preview changes" },
                { value: "compare", label: "Compare calls" },
                { value: "gate", label: "Check reviewed calls" },
              ]} />
            </div>
            <p className="base-help" role="status">{proveCommands[mode].hint}</p>
            {mode !== "preview" && (
              <p className="base-help">
                Use a <a href="/docs/prove#isolate-execution">local runtime image</a> on a disposable runner without secrets.
                Keep the report private.
              </p>
            )}
          </div>
        )}
        <div className="setup-links">
          {agent && <CopyButton label="Copy agent prompt" value={toolPrompts.prove} />}
          <a className="text-link" href="/docs/prove">Prove guide <Arrow /></a>
        </div>
      </div>
      <div className="setup-output release-commands">
        {agent ? (
          <CodeBlock title="Read-only prompt" code={toolPrompts.prove} />
        ) : (
          <>
            <CodeBlock title="In the ci-kit checkout" code={sourceInstall} />
            <CodeBlock title="In your repository" code={proveCommands[mode].code} />
          </>
        )}
      </div>
    </div>
  );
}
