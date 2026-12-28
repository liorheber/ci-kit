import { useState } from "react";
import { toolPrompts } from "../agents";
import { REPO } from "../data";
import { licenseCommands, licenseWorkflow } from "../license";
import { sourceInstall } from "../onboarding";
import { licensePath } from "../setupArchive";
import type { Method } from "../workflows";
import { CodeBlock } from "./CodeBlock";
import { CopyButton } from "./CopyButton";
import { Arrow } from "./Icons";
import { Picker } from "./Picker";
import { WorkflowFile } from "./WorkflowFile";

function LicenseActions() {
  const [full, setFull] = useState(false);
  const [strict, setStrict] = useState(false);
  const [sha, setSha] = useState("");
  const invalid = sha !== "" && !/^[a-f0-9]{40}$/i.test(sha);
  return (
    <div className="first-run workflow-start">
      <div className="quick-copy">
        <h3>Check licenses on pull requests</h3>
        <p>
          Add your <a href="/docs/license#define-a-policy">license policy</a> to .ci-kit.yml.
          This read-only job uses local evidence. A fresh checkout can lack license files.
        </p>
        <WorkflowFile path={licensePath} yaml={licenseWorkflow(invalid ? "" : sha, strict, full)} ai={false} />
      </div>
      <div className="workflow-options">
        <h4>Action version</h4>
        <p>The default workflow pins v0.5.0. To build from source instead, choose a reviewed <a href={REPO + "/commits/main/actions/license"}>ci-kit commit</a> that includes License.</p>
        <div className="action-options">
          <label className="provider-field">
            Custom commit SHA (optional)
            <input className="license-sha" placeholder="Use v0.5.0" value={sha} autoComplete="off"
              aria-invalid={invalid} spellCheck={false} onChange={(event) => setSha(event.target.value.trim())} />
          </label>
          <p className="base-help" role="status">
            {invalid ? "Use 40 hexadecimal characters. The workflow still uses v0.5.0." :
              sha ? "This builds from your commit with Go 1.22.2 or later. Verify it before merging." :
                "The workflow verifies the release binary. No Go installation needed."}
          </p>
          <label className="comment-choice">
            <input type="checkbox" checked={full} onChange={(event) => setFull(event.target.checked)} />
            Scan all dependencies
          </label>
          <p className="base-help">{full ? "Use a full scan for policy changes." : "Only check dependency changes since the PR base."}</p>
          <label className="comment-choice">
            <input type="checkbox" checked={strict} onChange={(event) => setStrict(event.target.checked)} />
            Fail on unresolved reviews
          </label>
          <p className="base-help">Blocked terms always fail. The policy can also require strict checks.</p>
        </div>
        <div className="setup-links">
          <a className="text-link" href="/docs/license#github-actions">License guide <Arrow /></a>
        </div>
      </div>
    </div>
  );
}

export function LicenseSetup({ method }: { method: Method }) {
  const [mode, setMode] = useState<keyof typeof licenseCommands>("inventory");
  if (method === "GitHub Actions") return <LicenseActions />;
  const agent = method === "Coding agents";
  return (
    <div className="setup-grid">
      <div className="setup-steps">
        <h3>{agent ? "Review licenses with an agent" : "Check dependency licenses"}</h3>
        <p className="setup-direction">
          <a href="/docs/cli#install-locally">Install ci-kit v0.5.0 or later</a> and put it on PATH.{" "}
          {agent ? "Paste this prompt in your project for a read-only inventory without provider calls."
            : "Run the check from your project root. It reads local Go and npm files without installing packages."}
        </p>
        {!agent && (
          <div className="action-options">
            <div className="provider-field">
              <Picker label="Offline check" value={mode} onChange={setMode} items={[
                { value: "inventory", label: "Full inventory" },
                { value: "changes", label: "Changed dependencies" },
                { value: "strict", label: "Strict policy check" },
              ]} />
            </div>
            <p className="base-help" role="status">{licenseCommands[mode].hint}</p>
          </div>
        )}
        <div className="setup-links">
          {agent && <CopyButton label="Copy agent prompt" value={toolPrompts.license} />}
          <a className="text-link" href="/docs/license#define-a-policy">Define a policy <Arrow /></a>
        </div>
      </div>
      <div className="setup-output release-commands">
        {agent ? <CodeBlock title="Read-only prompt" code={toolPrompts.license} /> : (
          <>
            <CodeBlock title="Optional source build · ci-kit checkout" code={sourceInstall} />
            <CodeBlock title="In your repository" code={licenseCommands[mode].code} />
          </>
        )}
      </div>
    </div>
  );
}
