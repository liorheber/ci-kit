import { useState } from "react";
import { PR_BRIEF_JSON, PR_BRIEF_MARKDOWN } from "../data";

export function PrBriefDemo() {
  const [view, setView] = useState<"comment" | "json">("comment");

  return (
    <section id="pr-brief" className="border-t border-line py-20">
      <div className="mx-auto max-w-6xl px-4 sm:px-5">
        <div className="max-w-2xl">
          <h2 className="text-3xl font-semibold tracking-tight md:text-4xl">
            pr-brief writes why first, then how
          </h2>
          <p className="mt-4 max-w-[65ch] text-[15px] leading-7 text-mute">
            The command reads the title, body, commits, linked issues, and file tree. It posts a
            sticky comment for reviewers and a stable JSON object for coding agents. No API key
            is required.
          </p>
        </div>

        <div className="mt-10 grid grid-cols-1 gap-4 lg:grid-cols-[minmax(0,0.85fr)_minmax(0,1.15fr)]">
          <div className="panel min-w-0 rounded-2xl p-4 md:p-5">
            <div className="text-sm font-medium">Pull request diff</div>
            <div className="mono mt-1 text-xs text-mute">fix: expire sessions · Fixes #42</div>
            <pre className="mono mt-4 overflow-x-auto whitespace-pre-wrap break-all rounded-lg bg-ink p-3 text-[12px] leading-6 sm:whitespace-pre sm:break-normal">
{`migrations/001.sql
+ alter table users add column expires_at timestamptz;

src/auth/session.go
- func Session() {}
+ func Session() { panic("expired") }

src/ui/Button.tsx
- export function Button() { return null }
+ import moment from "moment"
+ export function Button() { return moment }`}
            </pre>
            <div className="mt-4 grid gap-2 text-sm">
              <div className="rounded-lg border border-line px-3 py-2">
                Blast radius: 3 files, 2 internal importers
              </div>
              <div className="rounded-lg border border-fail/50 bg-[#2a1614] px-3 py-2 text-[#ffb4ab]">
                Risk: migrations
              </div>
              <div className="rounded-lg border border-fail/50 bg-[#2a1614] px-3 py-2 text-[#ffb4ab]">
                Risk: auth
              </div>
              <div className="rounded-lg border border-warn/50 bg-[#2a2414] px-3 py-2 text-[#f0d48a]">
                Risk: UI without tests
              </div>
            </div>
          </div>

          <div className="panel min-w-0 overflow-hidden rounded-2xl">
            <div className="flex flex-wrap items-center justify-between gap-2 border-b border-line px-4 py-2">
              <div className="text-xs text-mute">Sticky comment or agent payload</div>
              <div className="flex gap-1">
                <button
                  type="button"
                  onClick={() => setView("comment")}
                  className={`rounded-md px-2.5 py-1 text-xs ${
                    view === "comment" ? "tab-active" : "hairline text-mute"
                  }`}
                >
                  GitHub PR comment
                </button>
                <button
                  type="button"
                  onClick={() => setView("json")}
                  className={`rounded-md px-2.5 py-1 text-xs ${
                    view === "json" ? "tab-active" : "hairline text-mute"
                  }`}
                >
                  --json
                </button>
              </div>
            </div>
            {view === "comment" ? (
              <article className="space-y-4 p-4 text-sm leading-6 md:p-5">
                <MarkdownLite source={PR_BRIEF_MARKDOWN} />
              </article>
            ) : (
              <pre className="mono max-h-[640px] overflow-auto whitespace-pre-wrap break-all p-4 text-[12px] leading-6">
                {PR_BRIEF_JSON}
              </pre>
            )}
          </div>
        </div>
      </div>
    </section>
  );
}

function MarkdownLite({ source }: { source: string }) {
  const blocks = source.split("\n");
  return (
    <div className="space-y-1">
      {blocks.map((line, i) => {
        if (line.startsWith("# ")) {
          return (
            <h3 key={i} className="text-lg font-semibold">
              {line.slice(2)}
            </h3>
          );
        }
        if (line.startsWith("## ")) {
          return (
            <h4 key={i} className="pt-3 text-base font-semibold">
              {line.slice(3)}
            </h4>
          );
        }
        if (line.startsWith("### ")) {
          return (
            <h5 key={i} className="pt-2 text-sm font-semibold text-paper">
              {line.slice(4)}
            </h5>
          );
        }
        if (line.startsWith("- [ ] ")) {
          return (
            <div key={i} className="flex gap-2 text-mute">
              <span className="mt-1 inline-block h-3.5 w-3.5 rounded-sm border border-line-strong" />
              <span>{line.slice(6)}</span>
            </div>
          );
        }
        if (line.startsWith("- ")) {
          return (
            <div key={i} className="break-words text-mute">
              {renderInline(line.slice(2))}
            </div>
          );
        }
        if (!line.trim()) return <div key={i} className="h-2" />;
        return (
          <p key={i} className="text-paper">
            {line}
          </p>
        );
      })}
    </div>
  );
}

function renderInline(text: string) {
  const parts = text.split(/(`[^`]+`)/g);
  return parts.map((part, i) =>
    part.startsWith("`") ? (
      <code key={i} className="mono text-paper">
        {part.slice(1, -1)}
      </code>
    ) : (
      <span key={i}>{part}</span>
    ),
  );
}
