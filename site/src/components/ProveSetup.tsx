import { toolPrompts } from "../agents";
import { REPO } from "../data";
import { sourceInstall } from "../onboarding";
import { firstRun, type Method } from "../workflows";
import { CodeBlock } from "./CodeBlock";
import { Arrow } from "./Icons";

export function ProveSetup({ method }: { method: Method }) {
  const actions = method === "GitHub Actions";
  const agent = method === "Coding agents";
  return (
    <div className="setup-grid">
      <div className="setup-steps">
        <h3>{actions ? "Use a separate runner" : agent ? "Ask for a preview" : "Build Prove from source"}</h3>
        <p className="setup-direction">
          {actions ? (
            <>Commit the reviewed calls on the base branch first. Use a disposable Linux runner without secrets.
              Install Go, Docker, jq and a trusted runtime image. Set PROVE_RUNTIME_ID to its full SHA-256 ID.</>
          ) : (
            <>Prove requires a <a href={REPO}>ci-kit source checkout</a> and Go 1.22.2 or later.
              Put the installed binary on PATH. In the target repo, preview both commits without running project code.</>
          )}
        </p>
        <div className="setup-links">
          <a className="text-link" href={actions ? REPO + "/blob/main/actions/prove/README.md" : "/docs/prove"}>
            {actions ? "Read-only job example" : "Prove guide"} <Arrow />
          </a>
        </div>
      </div>
      <div className="setup-output release-commands">
        {actions ? (
          <CodeBlock title="After full checkout" code={`- uses: liorheber/ci-kit/actions/prove@dc482c32c20f99087e0d0cec931668975817b04b
  with:
    image: \${{ vars.PROVE_RUNTIME_ID }}
    gate: .ci/prove.jsonl
    version: source`} />
        ) : agent ? (
          <CodeBlock title="Read-only prompt" code={toolPrompts.prove} />
        ) : (
          <>
            <CodeBlock title="In the ci-kit checkout" code={sourceInstall} />
            <CodeBlock title="In your repository" code={"ci-kit schema prove\n" + firstRun.prove} />
          </>
        )}
      </div>
    </div>
  );
}
