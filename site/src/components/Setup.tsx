import { useEffect, useState } from "react";
import { defaults, methods, tools, type Check, type Method } from "../workflows";
import { DoctorSetup } from "./DoctorSetup";
import { ReleaseSetup } from "./ReleaseSetup";
import { WorkflowStart } from "./WorkflowStart";
import { AgentStart, LocalStart } from "./LocalSetup";
import { Terminal, ToolIcon } from "./Icons";
import "./setup.css";

const targets = ["PR checks", "ci-doctor", "release"] as const;
const routes = ["#start", "#start/cli", "#start/agents"];
const anchors = ["cli", "agents", "ci-doctor", "release", "jev-lint", ...tools.map(({ name }) => name)];

export function Setup() {
  const [target, setTarget] = useState<(typeof targets)[number]>("PR checks");
  const [method, setMethod] = useState<Method>("GitHub Actions");
  const [initial, setInitial] = useState<Check[]>(defaults);

  useEffect(() => {
    function fromHash() {
      const hash = location.hash.replace(/^#start\/jev-lint$/, "#start/lint");
      const tool = tools.find(({ name }) => hash === "#start/" + name);
      const selected = targets.find((name) => hash === "#start/" + name);
      if (!tool && !selected && !routes.includes(hash)) return;
      setTarget(selected ?? "PR checks");
      setInitial(tool ? [tool.name] : defaults);
      setMethod(methods[routes.indexOf(hash)] ?? methods[0]);
    }
    fromHash();
    window.addEventListener("hashchange", fromHash);
    return () => window.removeEventListener("hashchange", fromHash);
  }, []);

  function choose(name: typeof target, mode: Method) {
    setTarget(name);
    setMethod(mode);
    if (name !== target) setInitial(defaults);
    const hash = name === "PR checks" ? routes[methods.indexOf(mode)] : "#start/" + name;
    history.replaceState(history.state, "", hash);
  }

  return (
    <section className="setup" id="start" aria-labelledby="setup-title">
      {anchors.map((name) => <span key={name} className="anchor" id={"start/" + name} />)}
      <div className="wrap">
        <div className="setup-header">
          <div className="setup-title-row">
            <h2 id="setup-title"><Terminal />Get started</h2>
            <div className="setup-target" role="group" aria-label="What to set up">
              {targets.map((name) => (
                <button key={name} aria-pressed={target === name} onClick={() => choose(name, method)}>
                  {name !== "PR checks" && <ToolIcon name={name} />}
                  {name}
                </button>
              ))}
            </div>
          </div>
          <div className="setup-methods" role="group" aria-label="Setup method">
            {methods.map((name) => (
              <button key={name} aria-pressed={method === name} onClick={() => choose(target, name)}>
                {name}
              </button>
            ))}
          </div>
        </div>
        {target === "ci-doctor" ? (
          <DoctorSetup method={method} />
        ) : target === "release" ? (
          <ReleaseSetup method={method} />
        ) : method === "Coding agents" ? (
          <AgentStart checks={initial} />
        ) : method === "Local CLI" ? (
          <LocalStart checks={initial} />
        ) : (
          <WorkflowStart key={initial.join()} initial={initial} />
        )}
      </div>
    </section>
  );
}
