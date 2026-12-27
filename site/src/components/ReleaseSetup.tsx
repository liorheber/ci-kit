import { useState } from "react";
import { audiences, releaseCommand, releaseInstructions, type Audience } from "../release";
import type { Method } from "../workflows";
import { CodeBlock } from "./CodeBlock";
import { CopyButton } from "./CopyButton";
import { Arrow } from "./Icons";
import { Picker } from "./Picker";

const hints = {
  developers: "Includes source links and rollout risks.",
  customers: "Hides PR and commit references. Review for private details before sharing.",
  internal: "Includes maintenance, tests and CI changes.",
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
      <p className="base-help" aria-live="polite">{hints[audience]}</p>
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
            : "Paste the prompt and expected commit SHA into your agent. Save it in AGENTS.md for future reviews."}
        </p>
        <div className="action-options">
          <ReleaseOptions audience={audience} check={check} select={setAudience} setCheck={setCheck} />
        </div>
        <div className="setup-links">
          {!local && (
            <CopyButton key={audience + check} value={releaseInstructions(audience, check)} label="Copy agent prompt" />
          )}
          <a className="text-link" href="/docs/release">
            Release guide <Arrow />
          </a>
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
