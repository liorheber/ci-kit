import { toolPrompts } from "../agents";
import { REPO } from "../data";
import { sourceInstall } from "../onboarding";
import { proveGuide } from "../prove";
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
            <>The starter workflow skips Prove. Use a disposable runner without secrets. Preinstall a trusted
              source build, Docker, jq and a reviewed local runtime image. Set PROVE_RUNTIME_ID to its full SHA-256 ID.</>
          ) : (
            <>Prove requires a <a href={REPO}>ci-kit source checkout</a> and Go 1.22.2 or later.
              Put the installed binary on PATH. In the target repo, preview both commits without running project code.</>
          )}
        </p>
        <div className="setup-links">
          <a className="text-link" href={actions ? proveGuide + "#github-actions" : "/docs/prove"}>
            {actions ? "Read-only job example" : "Prove guide"} <Arrow />
          </a>
        </div>
      </div>
      <div className="setup-output release-commands">
        {actions ? (
          <CodeBlock title="Preview the PR commits" code={'ci-kit prove --dry-run --base "$BASE" --head "$HEAD_SHA" --json'} />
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
