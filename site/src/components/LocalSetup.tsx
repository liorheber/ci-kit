import { useState } from "react";
import { agentGuide, agentSkill, setupPrompt, sourceInstall } from "../onboarding";
import preview from "../init-preview.json";
import { setupFile, type Check } from "../workflows";
import { CodeBlock } from "./CodeBlock";
import { CopyButton } from "./CopyButton";
import { Guide } from "./Guide";
import { Arrow } from "./Icons";

export function AgentStart({ checks }: { checks: Check[] }) {
  const [review, setReview] = useState(false);
  const text = review ? setupFile("Coding agents", checks).code : setupPrompt;
  return (
    <div className="first-run agent-start">
      <div>
        <h3>{review ? "Review a committed diff." : "Set up ci-kit with your agent."}</h3>
        <p>Open your target repository in your coding agent and paste the prompt there.</p>
        <div className="prompt-box">
          <CopyButton key={text} value={text} label={review ? "Copy review prompt" : "Copy setup prompt"} />
          <details>
            <summary>Read the prompt</summary>
            <pre tabIndex={0}>{text}</pre>
          </details>
        </div>
        <button className="text-link" onClick={() => setReview(!review)}>
          {review ? "Back to setup" : "Review a PR instead"} <Arrow />
        </button>
      </div>
      <aside>
        <h4>{review ? "What to check" : "What the agent will do"}</h4>
        <p>{review
          ? "Check the base and head revisions, then inspect the JSON evidence for each finding."
          : "Inspect existing CI, preview changes when supported, then merge missing checks and verify them on a real diff."}</p>
        <div className="setup-links">
          <a href={agentGuide}>AGENTS.md</a>
          <a href={agentSkill}>Agent skill</a>
          <a href="/docs/agents">Agent guide</a>
        </div>
        <Guide topic="agents" message={review
          ? "A likely test gap is a clue. Run the relevant tests before deciding what to change."
          : "The setup prompt keeps model calls off and leaves pushing, publishing and repairs to you."} />
      </aside>
    </div>
  );
}

function Preview() {
  return (
    <details className="init-preview">
      <summary>Example preview · TypeScript shop</summary>
      <p>Recorded with the source CLI in a disposable repo with a nested app, Storybook and a workflow named Shop CI.</p>
      <p><code>detected</code> · {preview.detected.join(", ")}</p>
      <p><code>presets</code> · {preview.presets.join(", ")}</p>
      <p><code>files[].action</code> can be <b>create</b>, <b>keep</b> or <b>replace</b>. The proposed <code>preview</code> can differ from a file marked keep.</p>
      {preview.files.map((file) => (
        <details key={file.path}>
          <summary><b>{file.action}</b> <code>{file.path}</code></summary>
          <CodeBlock code={file.preview} title={file.path} />
        </details>
      ))}
      <p><code>suggestions[]</code></p>
      {preview.suggestions.map((item) => (
        <p key={item.tool}>{item.reason} <code>{item.command}</code></p>
      ))}
      <p>With AI enabled, <code>local_providers</code> reports names from the local shell only. This example has no access to your repo or its secrets.</p>
    </details>
  );
}

export function LocalStart({ checks }: { checks: Check[] }) {
  return (
    <div className="first-run cli-start">
      <div>
        <h3>Start with <code>ci-kit init</code></h3>
        <p><a href="/docs/cli">Install the CLI</a> and run it from the target repository. Use a source build to generate the four-check workflow. Review the policy and workflow before committing.</p>
        <CodeBlock title="Target repository" code="ci-kit init" />
        <details className="local-checks">
          <summary>Review a committed diff</summary>
          <CodeBlock title="Terminal" code={setupFile("Local CLI", checks).code} />
        </details>
        <Guide topic="cli" message="For the one-file setup, use GitHub Actions. The CLI also creates a policy tailored to your project." />
      </div>
      <aside>
        <h4>Preview and switch modes</h4>
        <p><b>Source build required.</b> The v0.4.0 installer predates this workflow and its preview options. With Go 1.22.2 or later, run this in the <a href="https://github.com/liorheber/ci-kit">ci-kit source checkout</a>.</p>
        <CodeBlock title="ci-kit source checkout" code={sourceInstall} />
        <p>Return to your target repo. Use the newly installed binary. Check the schema, then preview without writing files.</p>
        <CodeBlock title="Target repository" code={"ci-kit schema init\nci-kit init --dry-run --json"} />
        <Preview />
        <p>Use <code>ci-kit init --ai</code> to opt into sharing changes with providers. Charges may apply. Use <code>ci-kit init --offline</code> to switch the stock workflow back.</p>
        <p>Plain init keeps existing AI settings. Customized workflows and legacy policies stay in place. <b>Warning</b> · <code>--force</code> can overwrite your work.</p>
        <p>Plain lint discovers Gateway and TypeSafe. With the source build, <code>ci-kit lint --provider auto</code> also checks OpenAI and Anthropic. <a href="/docs/lint">Review provider settings</a></p>
      </aside>
    </div>
  );
}
