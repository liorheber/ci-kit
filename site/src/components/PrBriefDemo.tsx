import { Guide } from "./Guide";
import { useState } from "react";
import { PR_BRIEF, renderBriefMarkdown } from "../data";
import { CopyButton } from "./CopyButton";
import "./review.css";

const FILES = [
  {
    path: "src/ui/Button.tsx",
    kind: "Modified",
    diff: '  <Action\n-   color="blue"\n+   color="green"\n    label="Checkout"\n  />',
    review: "Does the new green button stay legible when you hover or focus it?",
  },
  {
    path: "src/cart.ts",
    kind: "Modified",
    diff: "  console.log(cart.id)\n+ console.log(cart)\n  const { total, tax } = cart\n  return total + tax",
    review: "Line 14 now prints the entire cart. Remove this log before merging.",
  },
  {
    path: "src/Checkout.tsx",
    kind: "Caller",
    diff: 'import { Button } from "./ui/Button"\nimport { price } from "./cart"',
    review: "Checkout imports both changed files. Check the button and total together here.",
  },
];

export function PrBriefDemo({ compact = false }: { compact?: boolean }) {
  const [view, setView] = useState<"Brief" | "Markdown" | "JSON">("Brief");
  const [file, setFile] = useState(FILES[0]);
  const [checked, setChecked] = useState<string[]>([]);
  const [expanded, setExpanded] = useState(false);
  const checklist = PR_BRIEF.checklist;
  const markdown = renderBriefMarkdown(checked);
  const source =
    view !== "JSON"
      ? markdown
      : JSON.stringify(
          {
            ok: true,
            command: "pr-brief",
            base: "f712391",
            head: PR_BRIEF.commits[0].sha,
            brief: { ...PR_BRIEF, markdown },
          },
          null,
          2,
        );

  return (
    <>
      <div className="demo-grid review-demo">
        <div className="demo-panel" hidden={compact}>
          <h3>2 changed files and 1 caller</h3>
          <div className="review-files" role="group" aria-label="Inspect files">
            {FILES.map((item) => (
              <button key={item.path} aria-pressed={file === item} onClick={() => setFile(item)}>
                <svg
                  width="16"
                  height="16"
                  viewBox="0 0 16 16"
                  fill="none"
                  stroke="currentColor"
                  strokeWidth="1.3"
                  aria-hidden="true"
                >
                  {item.kind === "Caller" ? (
                    <path d="M3 2v6a2 2 0 0 0 2 2h8M9 6l4 4-4 4" />
                  ) : (
                    <path d="M3 1.5h6l4 4v9H3zM9 2v4h4M5 9h6M5 12h4" />
                  )}
                </svg>
                <code>{item.path}</code>
                <span>{item.kind}</span>
              </button>
            ))}
          </div>
          <div className="review-diff mono" key={file.path} aria-label={file.path}>
            {file.diff.split("\n").map((line) => (
              <div key={line} className={line[0] === "+" ? "added" : line[0] === "-" ? "removed" : ""}>
                <code>{line}</code>
              </div>
            ))}
          </div>
          <p className="review-note" aria-live="polite">
            {file.review}
          </p>
        </div>
        <div className="demo-panel">
          <div className="demo-options review-tabs" role="group" aria-label="Brief format">
            {(["Brief", "Markdown", "JSON"] as const).map((item) => (
              <button key={item} aria-pressed={item === view} onClick={() => setView(item)}>
                {item}
              </button>
            ))}
          </div>
          {view === "Brief" ? (
            <div className="brief-output">
              <div className="review-heading">
                <img src="/favicon.svg" width="28" height="23" alt="" />
                <h3>{PR_BRIEF.title}</h3>
                <span>PR #42</span>
              </div>
              <p className="review-note">
                The checkout button changes from blue to green. Checkout.tsx imports both the button and the cart
                helper.
              </p>
              <div className="review-risk">
                <strong>Review risk</strong>
                <p>The button changed without an accompanying test update.</p>
              </div>
              <div className="review-heading">
                <strong>Review checklist</strong>
                <span role="status">
                  {checked.length} of {checklist.length} done
                </span>
              </div>
              {(expanded ? checklist : checklist.slice(-3)).map((item) => (
                <label key={item}>
                  <input
                    type="checkbox"
                    checked={checked.includes(item)}
                    onChange={(event) =>
                      setChecked(
                        event.target.checked ? [...checked, item] : checked.filter((question) => question !== item),
                      )
                    }
                  />
                  <span>{item}</span>
                </label>
              ))}
              <button className="review-expand" aria-expanded={expanded} onClick={() => setExpanded(!expanded)}>
                {expanded ? "Show fewer checks" : `Show all ${checklist.length} checks`}
              </button>
            </div>
          ) : (
            <div className="brief-output review-code">
              <div className="review-bar">
                <code>{view === "Markdown" ? "pr-brief.md" : "pr-brief.json"}</code>
                <CopyButton key={view} value={source} />
              </div>
              <pre key={view} tabIndex={0}>
                {source}
              </pre>
            </div>
          )}
        </div>
      </div>
      <Guide
        topic="pr-brief"
        mood={checked.length === checklist.length ? "happy" : "guide"}
        message={
          view === "Markdown"
            ? "Copy this into a pull request description. Your completed checks are marked with an x."
            : view === "JSON"
              ? "An agent can read the risks and callers directly from this report. The markdown field includes your review progress."
              : checked.length === checklist.length
                ? "All checks reviewed! Copy the Markdown to share your completed checklist with the team."
                : checked.length
                  ? "I’ve kept your progress in the brief. Switch to Markdown to copy it or keep working through the review."
                  : "Check a review item, then switch to Markdown to copy your progress. Use JSON to send the same brief to an agent."
        }
      />
    </>
  );
}
