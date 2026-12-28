import { useLayoutEffect, useState } from "react";
import { defaults, localChecks, methods, tools, workflowTools, type Method, type WorkflowCheck } from "../workflows";
import { DoctorSetup } from "./DoctorSetup";
import { LicenseSetup } from "./LicenseSetup";
import { ProveSetup } from "./ProveSetup";
import { TestCheckSetup } from "./TestCheckSetup";
import { ReleaseSetup } from "./ReleaseSetup";
import { WorkflowStart } from "./WorkflowStart";
import { AgentStart, LocalStart } from "./LocalSetup";
import { Arrow, Terminal, ToolIcon } from "./Icons";
import "./setup.css";

const modes = ["", "cli", "agents"];
type SetupTool = WorkflowCheck | "prove" | "license" | "test-check";
const setupTools: SetupTool[] = [...workflowTools.map(({ name }) => name), "prove", "license", "test-check"];
const anchors = [
  "cli", "agents", "jev-lint",
  ...setupTools.flatMap((name) => [name, name + "/cli", name + "/agents"]),
];

function route(method: Method, tool?: SetupTool) {
  return ["#start", tool, modes[methods.indexOf(method)]].filter(Boolean).join("/");
}

export function Setup({ preferredTool }: { preferredTool?: SetupTool }) {
  const [method, setMethod] = useState<Method>("GitHub Actions");
  const [target, setTarget] = useState<SetupTool>();

  useLayoutEffect(() => {
    function fromHash() {
      const [base, name, variant] = location.hash.replace(/^#start\/jev-lint$/, "#start/lint").split("/");
      if (base !== "#start") return;
      const tool = setupTools.find((item) => item === name);
      setTarget(tool);
      setMethod(methods[modes.indexOf(tool ? variant : name)] ?? methods[0]);
    }
    fromHash();
    window.addEventListener("hashchange", fromHash);
    return () => window.removeEventListener("hashchange", fromHash);
  }, []);

  function choose(mode: Method) {
    if (mode === method) return;
    setMethod(mode);
    history.replaceState(history.state, "", route(mode, target));
  }

  const check = tools.find(({ name }) => name === (target ?? preferredTool));
  const checks = check ? [check.name] : localChecks;
  const actions = method === "GitHub Actions";
  return (
    <section className="setup" id="start" aria-labelledby="setup-title">
      {anchors.map((name) => (
        <span key={name} className="anchor" id={"start/" + name} />
      ))}
      <div className="wrap">
        <div className="setup-header">
          <h2 id="setup-title">
            {target ? <ToolIcon name={target} /> : <Terminal />}
            Get started
          </h2>
          <div className="setup-methods segments" role="group" aria-label="Setup method">
            {methods.map((name) => (
              <button key={name} aria-pressed={method === name} onClick={() => choose(name)}>
                {name}
              </button>
            ))}
          </div>
        </div>
        {target === "test-check" ? (
          <TestCheckSetup key={method} method={method} />
        ) : target === "license" ? (
          <LicenseSetup method={method} />
        ) : target === "prove" ? (
          <ProveSetup key={method} method={method} />
        ) : target === "ci-doctor" ? (
          <DoctorSetup key={method} method={method} />
        ) : target === "release" && !actions ? (
          <ReleaseSetup method={method} />
        ) : method === "Coding agents" ? (
          <AgentStart checks={checks} />
        ) : method === "Local CLI" ? (
          <LocalStart checks={checks} />
        ) : (
          <WorkflowStart key={target} initial={target ? [target] : defaults} customize={!!target} />
        )}
        <div className="advanced-setup" key={route(method, target)}>
          {target && (
            <a href={route(method)} onClick={() => {
              // Editing the workflow may already have reset the URL without a hashchange.
              if (location.hash === route(method)) setTarget(undefined);
            }}>
              <Terminal />
              {actions ? "Use the full workflow" : "Set up ci-kit"} <Arrow />
            </a>
          )}
          {target !== "test-check" && (
            <a href={route(method, "test-check")}>
              <ToolIcon name="test-check" />
              Check new tests <Arrow />
            </a>
          )}
          {target !== "license" && (
            <a href={route(method, "license")}>
              <ToolIcon name="license" />
              Check dependency licenses <Arrow />
            </a>
          )}
          {target !== "prove" && (
            <a href={route(method, "prove")}>
              <ToolIcon name="prove" />
              Compare behavior <Arrow />
            </a>
          )}
          {target !== "ci-doctor" && (
            <details>
              <summary>
                <ToolIcon name="ci-doctor" />
                {actions ? "Diagnose other workflows" : "Investigate a failed run"}
              </summary>
              <DoctorSetup method={method} />
            </details>
          )}
          {actions ? (
            <a href="/docs/release#authorize-writes">
              <ToolIcon name="release" />
              Prepare a release draft <Arrow />
            </a>
          ) : target !== "release" && (
            <details>
              <summary>
                <ToolIcon name="release" />
                Review release notes
              </summary>
              <ReleaseSetup method={method} />
            </details>
          )}
        </div>
      </div>
    </section>
  );
}
