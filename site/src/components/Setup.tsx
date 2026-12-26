import { strToU8, zipSync } from "fflate";
import { useEffect, useMemo, useState } from "react";
import { providers } from "../doctor";
import {
  policy,
  type Options,
  LINT_RULE,
  tools,
  defaults,
  methods,
  setupFile,
  validBranch,
  type Method,
  type Check,
} from "../workflows";
import { DoctorSetup } from "./DoctorSetup";
import { CodeBlock } from "./CodeBlock";
import { Guide } from "./Guide";
import { Arrow, Terminal, ToolIcon } from "./Icons";
import "./setup.css";

// Standalone downloads can lose a leading dot. Keep the exact paths inside the archive.
function WorkflowDownload({ workflow, lint }: { workflow: string; lint?: string }) {
  const url = useMemo(() => {
    const files: Record<string, Uint8Array> = { ".github/workflows/ci-kit.yml": strToU8(workflow + "\n") };
    if (lint) files[".ci-kit.yml"] = strToU8(lint + "\n");
    // A fixed local time keeps the prerendered and hydrated ZIP bytes identical.
    const bytes = zipSync(files, { level: 0, mtime: new Date(2026, 0, 1) });
    return "data:application/zip;base64," + btoa(String.fromCharCode(...bytes));
  }, [workflow, lint]);

  return (
    <div className="download">
      <span>{lint ? "Workflow + lint rule" : "Workflow"}</span>
      <a href={url} download="ci-kit-setup.zip">
        <Arrow direction="down" /> Download ZIP
      </a>
    </div>
  );
}

function hint(method: Method, checks: Check[]) {
  if (checks.includes("visual-diff")) {
    if (method === "GitHub Actions")
      return "Both branches need an npm lockfile and a build-storybook script. I’ll save the screenshots as a workflow artifact.";
    if (method === "Local CLI")
      return "You’ll need an npm lockfile and a build-storybook script. This dry run lists affected stories before you take screenshots.";
    return "Build Storybook into storybook-head first. The agent uses its index to list affected stories.";
  }
  if (checks.includes("lint")) {
    if (method === "GitHub Actions" && checks.includes("pr-brief"))
      return "The brief runs first, so reviewers can still read it if a debug log fails the check.";
    return "Try adding console.log(total) in price.ts. The rule checks new lines and leaves existing logs alone.";
  }
  return "The brief follows imports to find callers outside the diff. Check those files before you merge.";
}

export function Setup() {
  const [doctor, setDoctor] = useState(false);
  const [method, setMethod] = useState<Method>("GitHub Actions");
  const [checks, setChecks] = useState<Check[]>(defaults);
  const [options, setOptions] = useState<Options>({});
  const [branch, setBranch] = useState("");
  const [showRule, setShowRule] = useState(false);

  useEffect(() => {
    function selectFromHash() {
      const tool = tools.find(
        ({ name }) => location.hash.replace(/^#start\/jev-lint$/, "#start/lint") === `#start/${name}`,
      );
      const diagnose = location.hash === "#start/ci-doctor";
      if (!tool && !diagnose && location.hash !== "#start") return;
      setDoctor(diagnose);
      setOptions({});
      setChecks(tool ? [tool.name] : defaults);
      setMethod("GitHub Actions");
      setShowRule(false);
    }
    selectFromHash();
    window.addEventListener("hashchange", selectFromHash);
    return () => window.removeEventListener("hashchange", selectFromHash);
  }, []);

  function toggle(check: Check) {
    setChecks(
      tools.map(({ name }) => name).filter((name) => (name === check ? !checks.includes(name) : checks.includes(name))),
    );
    setShowRule(false);
    if (location.hash.startsWith("#start/")) history.replaceState(history.state, "", "#start");
  }

  const hasLint = checks.includes("lint");
  const hasVisual = checks.includes("visual-diff");
  const valid = validBranch(branch);
  const main = setupFile(method, checks, valid ? branch : "", options);
  const rule = {
    title: ".ci-kit.yml",
    code: method === "GitHub Actions" && options.lint ? policy(options.lint) : LINT_RULE,
  };
  const file = showRule ? rule : main;
  const actions = method === "GitHub Actions";
  const local = method === "Local CLI";

  return (
    <section className="setup" id="start" aria-labelledby="setup-title">
      <span className="anchor" id="start/ci-doctor" />
      <span className="anchor" id="start/jev-lint" />
      {tools.map(({ name }) => (
        <span className="anchor" id={`start/${name}`} key={name} />
      ))}
      <div className="wrap">
        <div className="setup-header">
          <div className="setup-title-row">
            <h2 id="setup-title">
              <Terminal />
              Get started
            </h2>
            <div className="setup-target" role="group" aria-label="What to set up">
              <button
                aria-pressed={!doctor}
                onClick={() => {
                  setDoctor(false);
                  history.replaceState(null, "", "#start");
                }}
              >
                PR checks
              </button>
              <button
                aria-pressed={doctor}
                onClick={() => {
                  setDoctor(true);
                  history.replaceState(null, "", "#start/ci-doctor");
                }}
              >
                <ToolIcon name="ci-doctor" />
                ci-doctor
              </button>
            </div>
          </div>
          <div className="setup-methods" role="group" aria-label="Setup method">
            {methods.map((name) => (
              <button
                key={name}
                aria-pressed={method === name}
                onClick={() => {
                  setMethod(name);
                  setShowRule(false);
                }}
              >
                {name}
              </button>
            ))}
          </div>
        </div>
        {doctor ? (
          <DoctorSetup method={method} />
        ) : (
          <div className="setup-grid">
            <div className="setup-steps">
              <fieldset>
                <legend>Choose your checks</legend>
                {tools.map(({ name, summary }) => {
                  const active = checks.includes(name);
                  const required = active && checks.length === 1;
                  return (
                    <label key={name} title={required ? "Select another check before removing this one" : undefined}>
                      <ToolIcon name={name} />
                      <span>
                        <strong className="mono">{name}</strong>
                        {summary}
                      </span>
                      <input type="checkbox" checked={active} disabled={required} onChange={() => toggle(name)} />
                    </label>
                  );
                })}
              </fieldset>
              {actions && (
                <div className="action-options">
                  {checks.map((name) => (
                    <label key={name}>
                      {name} provider
                      <select
                        value={options[name] || ""}
                        onChange={(event) => {
                          setShowRule(false);
                          setOptions({ ...options, [name]: event.target.value || undefined });
                        }}
                      >
                        <option value="">Local checks · no key</option>
                        {Object.entries(providers).map(([key, { name: label }]) => (
                          <option key={key} value={key}>
                            {label} ·{" "}
                            {name === "lint"
                              ? key === "typesafe" || key === "vercel"
                                ? "Jev"
                                : "Boolean"
                              : key === "typesafe"
                                ? "Jev"
                                : key === "vercel"
                                  ? "Advice + Jev"
                                  : "Advice"}
                          </option>
                        ))}
                        {name === "lint" && <option value="custom">Custom decision endpoint</option>}
                      </select>
                    </label>
                  ))}
                  <label className="comment-choice">
                    <input
                      type="checkbox"
                      checked={!!options.comments}
                      onChange={(e) => {
                        setOptions({ ...options, comments: e.target.checked });
                        setShowRule(false);
                      }}
                    />
                    Update sticky PR comments
                  </label>
                  <p className="base-help">
                    {options.comments
                      ? "Each check updates one comment with pull-requests: write."
                      : "Read-only token. Results stay in the workflow."}
                    {(options.comments || checks.some((name) => options[name])) &&
                      " Jobs with secrets or writes skip forks. Run them only on trusted code."}
                  </p>
                  {checks.some((name) => options[name]) && (
                    <p className="base-help">
                      Set the referenced secrets in GitHub.
                      {hasLint && options.lint && " Lint sends diff content. Decisions can block."}
                      {hasLint &&
                        options.lint === "custom" &&
                        " Set DECISION_BASE_URL in trusted repository variables."}
                      {options["pr-brief"] &&
                        checks.includes("pr-brief") &&
                        " PR Brief shares limited paths and change metadata."}
                      {hasVisual && options["visual-diff"] && " Visual Diff shares only failure measurements."}
                    </p>
                  )}
                </div>
              )}
              <div className="base-select">
                <label htmlFor="base-branch">Base branch</label>
                <input
                  id="base-branch"
                  type="text"
                  list="branch-presets"
                  autoComplete="off"
                  autoCapitalize="none"
                  spellCheck={false}
                  value={branch}
                  maxLength={180}
                  placeholder={actions ? "Auto · PR target" : "Auto · main or master"}
                  aria-invalid={!valid}
                  aria-describedby="base-help"
                  onChange={(event) => {
                    setBranch(event.target.value);
                    setShowRule(false);
                  }}
                />
                <datalist id="branch-presets">
                  <option value="main" />
                  <option value="master" />
                </datalist>
              </div>
              <p id="base-help" className="base-help" role="status">
                {!valid ? (
                  "Enter a branch name like trunk or release/next without the origin/ prefix."
                ) : branch ? (
                  <>
                    Compare the current checkout with <code>{branch}</code>.
                  </>
                ) : actions ? (
                  "Uses the PR target, usually main or master."
                ) : (
                  "Uses the current checkout. Leave blank to detect the base."
                )}
              </p>
              <p className="setup-direction">
                {actions ? (
                  <>
                    Extract the ZIP at the repo root. {hasLint && "Merge the rules into any existing policy. "}Review
                    and commit the files, then open a pull request.
                  </>
                ) : local ? (
                  <>Run these commands at the repo root after committing your changes.</>
                ) : (
                  <>
                    Install the <a href="/docs/cli">CLI</a> in your agent’s environment. Append the instructions to{" "}
                    <code>AGENTS.md</code>.
                  </>
                )}
                {!actions && hasLint && (
                  <>
                    {" "}
                    Save <code>.ci-kit.yml</code> at the repo root.
                  </>
                )}
              </p>
              <div className="setup-links">
                {local ? (
                  <a className="text-link" href="/docs/cli">
                    Install the CLI <Arrow />
                  </a>
                ) : !actions ? (
                  <a className="text-link" href="/docs/agents">
                    Agent guide <Arrow />
                  </a>
                ) : (
                  !hasVisual && (
                    <a className="text-link" href={checks.length === 1 ? `/docs/${checks[0]}` : "/docs"}>
                      Setup guide <Arrow />
                    </a>
                  )
                )}
                {hasVisual && (
                  <a className="text-link" href="/docs/visual-diff">
                    Storybook setup <Arrow />
                  </a>
                )}
              </div>
              <div aria-live="polite">
                <Guide
                  topic={hasVisual ? "visual-diff" : actions && hasLint ? "start" : local ? "cli" : undefined}
                  message={hint(method, checks)}
                />
              </div>
            </div>
            <div className="setup-output">
              <div className="setup-editor" inert={!valid}>
                {hasLint && (
                  <div className="setup-tabs" role="group" aria-label="Setup files">
                    <button aria-pressed={!showRule} onClick={() => setShowRule(false)}>
                      {actions ? "Workflow" : local ? "Commands" : "Instructions"}
                    </button>
                    <button aria-pressed={showRule} onClick={() => setShowRule(true)}>
                      Lint rule
                    </button>
                  </div>
                )}
                <CodeBlock code={file.code} title={file.title} key={file.code} />
                {actions && valid && <WorkflowDownload workflow={main.code} lint={hasLint ? rule.code : undefined} />}
              </div>
            </div>
          </div>
        )}
      </div>
    </section>
  );
}
