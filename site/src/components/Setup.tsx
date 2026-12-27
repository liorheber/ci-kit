import { useEffect, useState } from "react";
import { defaults, localChecks, methods, tools, type Method, type WorkflowCheck } from "../workflows";
import { DoctorSetup } from "./DoctorSetup";
import { ReleaseSetup } from "./ReleaseSetup";
import { WorkflowStart } from "./WorkflowStart";
import { AgentStart, LocalStart } from "./LocalSetup";
import { Arrow, Terminal, ToolIcon } from "./Icons";
import "./setup.css";

const routes = ["#start", "#start/cli", "#start/agents"];
const anchors = ["cli", "agents", "ci-doctor", "release", "jev-lint", ...tools.map(({ name }) => name)];

export function Setup() {
  const [method, setMethod] = useState<Method>("GitHub Actions");
  const [initial, setInitial] = useState<WorkflowCheck[]>(defaults);
  const [customize, setCustomize] = useState(false);

  useEffect(() => {
    function fromHash() {
      const hash = location.hash.replace(/^#start\/jev-lint$/, "#start/lint");
      const tool = tools.find(({ name }) => hash === "#start/" + name);
      const mode = routes.indexOf(hash);
      if (!tool && mode < 0 && hash !== "#start/ci-doctor" && hash !== "#start/release") return;
      setInitial(tool ? [tool.name] : defaults);
      setCustomize(mode < 0);
      setMethod(methods[mode] ?? methods[0]);
    }
    fromHash();
    window.addEventListener("hashchange", fromHash);
    return () => window.removeEventListener("hashchange", fromHash);
  }, []);

  function choose(mode: Method) {
    if (mode === method) return;
    setMethod(mode);
    setInitial(defaults);
    setCustomize(false);
    history.replaceState(history.state, "", routes[methods.indexOf(mode)]);
  }

  return (
    <section className="setup" id="start" aria-labelledby="setup-title">
      {anchors.map((name) => (
        <span key={name} className="anchor" id={"start/" + name} />
      ))}
      <div className="wrap">
        <div className="setup-header">
          <h2 id="setup-title">
            <Terminal />
            Get started
          </h2>
          <div className="setup-methods" role="group" aria-label="Setup method">
            {methods.map((name) => (
              <button key={name} aria-pressed={method === name} onClick={() => choose(name)}>
                {name}
              </button>
            ))}
          </div>
        </div>
        {method === "Coding agents" ? (
          <AgentStart checks={localChecks} />
        ) : method === "Local CLI" ? (
          <LocalStart checks={localChecks} />
        ) : (
          <WorkflowStart key={initial.join() + customize} initial={initial} customize={customize} />
        )}
        <div className="advanced-setup" key={method}>
          <details>
            <summary>
              <ToolIcon name="ci-doctor" />
              {method === "GitHub Actions" ? "Diagnose other workflows" : "Investigate a failed run"}
            </summary>
            <DoctorSetup method={method} />
          </details>
          {method === "GitHub Actions" ? (
            <a href="/docs/release#authorize-writes">
              <ToolIcon name="release" />
              Prepare a release draft <Arrow />
            </a>
          ) : (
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
