import { useState } from "react";
import { audiences, releaseCommand, releaseInstructions, type Audience } from "../release";
import type { Method } from "../workflows";
import { CodeBlock } from "./CodeBlock";
import { Guide } from "./Guide";
import { Arrow } from "./Icons";
import { Picker } from "./Picker";

const hints = {
  developers: "Developers see sources and rollout caveats. Check the linked changes before sharing the notes.",
  customers:
    "Customer notes hide PR and commit references. Check the wording for private details and confirm what shipped.",
  internal: "Internal notes include routine maintenance, tests and CI work. Look for migration steps your team needs.",
};

export function ReleaseOptions({
  audience,
  check,
  select,
  setCheck,
}: {
  audience: Audience;
  check: boolean;
  select: (value: Audience) => void;
  setCheck: (value: boolean) => void;
}) {
  return (
    <>
      <div className="provider-field">
        <Picker label="Release audience" value={audience} items={audiences} onChange={select} />
      </div>
      <label className="comment-choice">
        <input type="checkbox" checked={check} onChange={(event) => setCheck(event.target.checked)} />
        Fail on release blockers or no entries
      </label>
      <p className="base-help" role="status">
        {check
          ? "The check fails if guidance is missing or the selected audience has no notes."
          : "A preview can succeed with blockers. Check readiness before sharing notes."}
      </p>
    </>
  );
}

export function ReleaseSetup({ method }: { method: Method }) {
  const [audience, setAudience] = useState<Audience>("developers");
  const [check, setCheck] = useState(false);
  const local = method === "Local CLI";

  return (
    <div className="setup-grid release-setup">
      <div className="setup-steps">
        <h3>{local ? "Review changes since the last tag" : "Review notes with an agent"}</h3>
        <p className="setup-direction">
          <a href="/docs/cli">Install the CLI</a> in a checkout with full history and tags.{" "}
          {local
            ? "Use --since with the previous tag if HEAD is already tagged."
            : "Add these instructions to AGENTS.md and supply the expected commit SHA."}
        </p>
        <div className="action-options">
          <ReleaseOptions audience={audience} check={check} select={setAudience} setCheck={setCheck} />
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
      <div className="setup-output release-commands">
        {local ? (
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
