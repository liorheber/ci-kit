import { useState } from "react";
import { audiences, releaseCommand, releaseInstructions, releaseWorkflow, type Audience } from "../release";
import type { Method } from "../workflows";
import { CodeBlock } from "./CodeBlock";
import { Guide } from "./Guide";
import { Arrow } from "./Icons";
import { Picker } from "./Picker";

const hints = {
  developers: "Developers see sources and rollout caveats. Check the linked changes before sharing the notes.",
  customers: "Customer notes hide PR and commit references. Check the wording for private details and confirm what shipped.",
  internal: "Internal notes include routine maintenance, tests and CI work. Look for migration steps your team needs.",
};

export function ReleaseSetup({ method }: { method: Method }) {
  const [audience, setAudience] = useState<Audience>("developers");
  const [check, setCheck] = useState(false);
  const actions = method === "GitHub Actions";
  const local = method === "Local CLI";

  return (
    <div className="setup-grid release-setup">
      <div className="setup-steps">
        <h3>
          {actions ? "Preview notes on each PR" : local ? "Review changes since the last tag" : "Review notes with an agent"}
        </h3>
        <p className="setup-direction">
          {actions ? (
            <>
              Save the workflow and open a PR. The read-only action puts the review in the job summary without posting a
              comment. No AI key required.
            </>
          ) : (
            <>
              <a href="/docs/cli">Install the CLI</a> in a checkout with full history and tags.{" "}
              {local ? (
                <>The report includes evidence. Use <code>--since</code> with the previous tag if HEAD is already tagged.</>
              ) : (
                <>Add these instructions to <code>AGENTS.md</code> and supply the expected commit SHA.</>
              )}
            </>
          )}
        </p>
        <div className="action-options">
          <div className="provider-field">
            <Picker label="Audience" value={audience} items={audiences} onChange={setAudience} />
          </div>
          <label className="comment-choice">
            <input type="checkbox" checked={check} onChange={(event) => setCheck(event.target.checked)} />
            Fail on blockers or no entries
          </label>
          <p className="base-help" role="status">
            {check
              ? "The check fails if guidance is missing or the selected audience has no notes."
              : "A preview can succeed with blockers. Check readiness before sharing notes."}
          </p>
        </div>
        <div className="setup-links">
          <a className="text-link" href="/docs/release">
            Release guide <Arrow />
          </a>
        </div>
        <div aria-live="polite">
          <Guide topic="release" message={hints[audience]} />
        </div>
      </div>
      <div className={actions ? "setup-output" : "setup-output release-commands"}>
        {actions ? (
          <CodeBlock title=".github/workflows/release.yml" code={releaseWorkflow(audience, check)} />
        ) : local ? (
          <>
            <CodeBlock title="Review with sources" code={releaseCommand(audience, check) + " --report"} />
            <CodeBlock title="Markdown notes" code={releaseCommand(audience, check) + " --markdown"} />
          </>
        ) : (
          <CodeBlock title="AGENTS.md" code={releaseInstructions(audience, check)} />
        )}
      </div>
    </div>
  );
}
