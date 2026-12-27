import { useMemo, useState } from "react";
import { providers } from "../doctor";
import { providerHelp } from "../onboarding";
import { archiveUrl, workflowPath } from "../setupArchive";
import {
  defaults,
  policy,
  tools,
  validBranch,
  workflow,
  workflowTools,
  type WorkflowCheck,
  type Check,
  type Options,
} from "../workflows";
import { BranchInput } from "./BranchInput";
import { CodeBlock, Workflow } from "./CodeBlock";
import { CopyButton } from "./CopyButton";
import { Guide } from "./Guide";
import { Arrow, ToolIcon } from "./Icons";
import { ReleaseOptions } from "./ReleaseSetup";
import { Picker } from "./Picker";

function providerChoices(check: Check) {
  const choices = [
    ...(check === "visual-diff" ? [] : [{ value: "", label: "Automatic", detail: "Actions secrets" }]),
    { value: "off", label: "Local checks", detail: "No key" },
    ...Object.entries(providers).map(([value, { name }]) => ({
      value,
      label: name,
      detail:
        value === "typesafe"
          ? "Jev"
          : value === "vercel"
            ? check === "lint"
              ? "Jev"
              : "Advice + Jev"
            : check === "lint"
              ? "Boolean"
              : "Advice",
    })),
  ];
  return check === "lint" ? [...choices, { value: "custom", label: "Custom decision endpoint" }] : choices;
}

function ProviderHelp() {
  return (
    <details className="provider-help">
      <summary>How providers are chosen</summary>
      <p>
        GitHub checks the named secrets at run time. Each role uses its first available key. A failed request does not
        switch providers.
      </p>
      <p>Automatic AI applies to PR Brief and Lint. Release notes and CI Doctor logs stay out of model calls.</p>
      <dl>
        <dt>Lint decisions</dt>
        <dd>AI_GATEWAY_API_KEY → TYPESAFE_API_KEY → JEV_API_KEY → OPENAI_API_KEY → ANTHROPIC_API_KEY</dd>
        <dt>PR advice</dt>
        <dd>OPENAI_API_KEY → ANTHROPIC_API_KEY → AI_GATEWAY_API_KEY</dd>
        <dt>Priority scoring</dt>
        <dd>TYPESAFE_API_KEY or JEV_API_KEY → AI_GATEWAY_API_KEY</dd>
      </dl>
      <p>
        OpenAI and Anthropic support boolean and weighted boolean lint questions. Gateway and TypeSafe also handle
        choice and score. Lint needs decision rules for model checks.
      </p>
      <p>
        Missing roles are skipped. Add secrets later in{" "}
        <a href={providerHelp}>Settings → Secrets and variables → Actions</a> without editing the automatic workflow.
      </p>
    </details>
  );
}

function WorkflowFile({ yaml, rule, ai }: { yaml: string; rule?: string; ai: boolean }) {
  const [saved, setSaved] = useState<string>();
  const url = useMemo(() => archiveUrl(yaml, rule), [yaml, rule]);
  return (
    <div className="workflow-file">
      <code>{workflowPath}</code>
      <div className="workflow-buttons">
        <CopyButton value={yaml} label="Copy workflow" key={yaml} onCopy={() => setSaved(url)} />
        <a href={url} download="ci-kit-setup.zip" onClick={() => setSaved(url)}>
          <Arrow direction="down" />
          Download ZIP
        </a>
      </div>
      <div role="status" className="workflow-notice">
        {saved && saved !== url && "Workflow changed. Copy or download the updated file."}
      </div>
      <details>
        <summary>
          View YAML <span>{ai ? "AI on trusted PRs" : "No model calls"}</span>
        </summary>
        <pre tabIndex={0} aria-label="Workflow YAML">
          <code>
            <Workflow code={yaml} />
          </code>
        </pre>
      </details>
    </div>
  );
}

const labels = {
  "pr-brief": "PR Brief",
  lint: "Lint",
  release: "Release",
  "ci-doctor": "CI Doctor",
  "visual-diff": "Visual Diff",
};

function FirstResults({ checks, comments, strict }: { checks: WorkflowCheck[]; comments: boolean; strict?: boolean }) {
  const descriptions = {
    "pr-brief": "Highlights risky lines, affected callers and tests to check.",
    lint: "Flags changed lines using your policy or all five presets in a temporary one.",
    release: strict
      ? "Checks release notes and fails on blockers or no entries."
      : "Previews notes and flags missing migration steps. Nothing is published.",
    "ci-doctor": "If a check fails, look in the job summary for a diagnosis and next steps.",
    "visual-diff": "Inspect changed stories and download the screenshot artifacts.",
  };
  return (
    <aside className="first-results">
      <h4>On your first pull request</h4>
      {checks.map((name) => (
        <div className="result-row" key={name}>
          <ToolIcon name={name} />
          <div>
            <a href={"/docs/" + name}>
              {labels[name]} <Arrow />
            </a>
            <p>{descriptions[name]}</p>
          </div>
        </div>
      ))}
      <Guide
        topic="start"
        message={
          comments
            ? "Trusted PRs from the same repo can update sticky comments. Fork and Dependabot PRs still get local checks, without comments or model keys."
            : "Read-only mode keeps the results in Actions. No PR write permission or comments. Fork and Dependabot PRs get local checks only."
        }
      />
    </aside>
  );
}

export function WorkflowStart({ initial, customize }: { initial: WorkflowCheck[]; customize: boolean }) {
  const [checks, setChecks] = useState(initial);
  const [options, setOptions] = useState<Options>({});
  const [branch, setBranch] = useState("");
  const [extraPolicy, setExtraPolicy] = useState(false);
  const modelChecks = tools.map(({ name }) => name).filter((name) => checks.includes(name));
  const hasReview = modelChecks.length > 0;
  const valid = !hasReview || validBranch(branch);
  const hasRelease = checks.includes("release");
  const hasLint = checks.includes("lint");
  const visual = checks.includes("visual-diff");
  const comments = hasReview && options.comments !== false;
  const ai = !!options.ai;
  const usesModels =
    ai &&
    modelChecks.some((name) =>
      name === "visual-diff" ? options[name] && options[name] !== "off" : options[name] !== "off",
    );
  const rule = hasLint && extraPolicy ? policy(ai ? (options.lint ?? "auto") : "off") + "\n" : undefined;
  const stock = checks.join() === defaults.join();
  const standard =
    stock &&
    !options.releaseCheck &&
    (!options.audience || options.audience === "developers") &&
    !branch &&
    comments &&
    !rule &&
    (!ai || (!options.lint && !options["pr-brief"]));

  function toggle(name: WorkflowCheck) {
    setChecks(
      workflowTools
        .map((tool) => tool.name)
        .filter((key) => (key === name ? !checks.includes(key) : checks.includes(key))),
    );
    if (location.hash.startsWith("#start/")) history.replaceState(history.state, "", "#start");
  }

  function reset() {
    setChecks(defaults);
    setOptions({});
    setBranch("");
    setExtraPolicy(false);
    history.replaceState(history.state, "", "#start");
  }

  return (
    <div className="first-run workflow-start">
      <div className="quick-copy">
        <h3>{rule ? "Add the workflow and policy." : "Copy one workflow. Open a pull request."}</h3>
        <p>
          {rule
            ? "Extract both files at the repo root. Merge the example into any existing policy."
            : stock
              ? "Get a PR review, lint checks, release notes and failure diagnosis. No local install, ci-kit account or API key needed."
              : "Commit this file to run " + checks.map((name) => labels[name]).join(", ") + " on pull requests."}
        </p>
        {valid ? (
          <WorkflowFile yaml={workflow(checks, hasReview ? branch : "", options)} rule={rule} ai={usesModels} />
        ) : (
          <p role="alert">Fix the base branch in Customize before copying.</p>
        )}
      </div>
      <div className="workflow-options">
        {hasReview && (
          <div className="ai-choice">
            <button
              role="switch"
              aria-checked={ai}
              aria-describedby="ai-disclosure"
              onClick={() => setOptions({ ...options, ai: !ai })}
            >
              Use AI on trusted PRs
              <span aria-hidden="true">
                {ai ? "On" : "Off"}
                <i />
              </span>
            </button>
            <p id="ai-disclosure">
              With AI on, providers may receive changed lines, file paths, policy questions and limited review metadata.
              Charges may apply.
              {ai &&
                (usesModels
                  ? " Without keys, local checks still run."
                  : " Choose a provider in Customize to enable model calls.")}
            </p>
            <ProviderHelp />
          </div>
        )}
        <details className="customize" open={customize}>
          <summary>
            Customize <span>{standard ? "Checks, rules and permissions" : "Custom workflow"}</span>
          </summary>
          <div className="setup-steps">
            <fieldset>
              <legend>Choose checks</legend>
              {workflowTools.map(({ name, summary }) => {
                const active = checks.includes(name);
                const required =
                  active && name !== "ci-doctor" && checks.every((key) => key === name || key === "ci-doctor");
                return (
                  <label key={name} title={required ? "Select another check before removing this one" : undefined}>
                    <ToolIcon name={name} />
                    <span>
                      <strong>{labels[name]}</strong>
                      {summary}
                    </span>
                    <input type="checkbox" checked={active} disabled={required} onChange={() => toggle(name)} />
                  </label>
                );
              })}
            </fieldset>
            {visual && (
              <p className="base-help">
                Both branches need an npm lockfile and a build-storybook script. Builds run in a separate read-only job
                without model keys or access to CI logs. Anyone with artifact access can see the static builds and
                screenshots. <a href="/docs/visual-diff">Storybook setup</a>
              </p>
            )}
            <div className="action-options">
              {hasReview && (
                <>
                  <label className="comment-choice">
                    <input
                      type="checkbox"
                      checked={comments}
                      onChange={(e) => setOptions({ ...options, comments: e.target.checked })}
                    />
                    Update sticky PR comments
                  </label>
                  <p className="base-help">
                    {comments
                      ? "Requests pull-requests: write for trusted PRs."
                      : "Read-only. No PR write permission or comments."}
                  </p>
                  {hasLint && (
                    <label className="comment-choice">
                      <input type="checkbox" checked={extraPolicy} onChange={(e) => setExtraPolicy(e.target.checked)} />
                      Include an example .ci-kit.yml in the ZIP
                    </label>
                  )}
                  {rule && <CodeBlock code={rule} title=".ci-kit.yml" />}
                  {ai ? (
                    modelChecks.map((name) => (
                      <div className="provider-field" key={name}>
                        <Picker
                          label={name + " provider"}
                          value={options[name] ?? (name === "visual-diff" ? "off" : "")}
                          items={providerChoices(name)}
                          onChange={(value) => setOptions({ ...options, [name]: value || undefined })}
                        />
                      </div>
                    ))
                  ) : (
                    <p className="base-help">
                      Offline disables model calls. Turn on AI above to override individual providers.
                    </p>
                  )}
                  {ai && hasLint && options.lint === "custom" && (
                    <p className="base-help">
                      Set DECISION_BASE_URL as a trusted Actions variable and DECISION_API_KEY as a secret.
                    </p>
                  )}
                  {ai && visual && (
                    <p className="base-help">
                      Visual Diff stays local unless you select a provider here. Only failure measurements are shared.
                    </p>
                  )}
                </>
              )}
              {hasRelease && (
                <ReleaseOptions
                  audience={options.audience ?? "developers"}
                  check={!!options.releaseCheck}
                  select={(audience) => setOptions({ ...options, audience })}
                  setCheck={(releaseCheck) => setOptions({ ...options, releaseCheck })}
                />
              )}
            </div>
            {hasReview && (
              <>
                <div className="base-select">
                  <label htmlFor="base-branch">Base branch</label>
                  <BranchInput
                    id="base-branch"
                    autoComplete="off"
                    autoCapitalize="none"
                    spellCheck={false}
                    value={branch}
                    maxLength={180}
                    placeholder="Auto · PR target"
                    aria-invalid={!valid}
                    aria-describedby="base-help"
                    onChange={setBranch}
                  />
                </div>
                <p id="base-help" className="base-help" role="status">
                  {!valid
                    ? "Use a branch like trunk or release/next without origin/."
                    : branch
                      ? "Compare with " + branch + "."
                      : "Defaults to the PR target."}
                  {hasRelease && branch && valid && " Release always reviews the original PR."}
                </p>
              </>
            )}
            <div className="setup-links">
              <button className="text-link" onClick={reset}>
                Restore default workflow
              </button>
              <a href="/docs">
                Setup guide <Arrow />
              </a>
            </div>
          </div>
        </details>
      </div>
      <FirstResults checks={checks} comments={comments} strict={options.releaseCheck} />
    </div>
  );
}
