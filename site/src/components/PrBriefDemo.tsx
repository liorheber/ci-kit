import { useState } from "react";
import { PR_BRIEF_JSON, PR_BRIEF_MARKDOWN } from "../data";

const ZONES = [
  { id: "migrations", label: "migrations", risk: "high", files: "migrations/001.sql" },
  { id: "auth", label: "auth", risk: "high", files: "src/auth/session.go" },
  { id: "ui", label: "ui", risk: "mid", files: "src/ui/Button.tsx" },
  { id: "api", label: "api caller", risk: "mid", files: "src/api/handler.go" },
] as const;

export function PrBriefDemo({ compact = false }: { compact?: boolean }) {
  const [view, setView] = useState<"human" | "agent">("human");
  const [zone, setZone] = useState<(typeof ZONES)[number]["id"]>("migrations");
  const active = ZONES.find((item) => item.id === zone) ?? ZONES[0];

  return (
    <section id={compact ? undefined : "pr-brief"} className={compact ? "" : "border-t border-line py-16 md:py-24"}>
      <div className={compact ? "" : "mx-auto max-w-6xl px-4 sm:px-5"}>
        {!compact ? (
          <div className="mb-10 grid gap-6 md:grid-cols-[minmax(0,0.9fr)_minmax(0,1.1fr)] md:items-end">
            <h2 className="display text-4xl md:text-6xl">Why first. Then how.</h2>
            <p className="max-w-[52ch] text-[15px] leading-7 text-mute">
              The raw diff stays on the left. The brief on the right is what a reviewer reads,
              or what an agent parses. Flip the view without leaving the pull request.
            </p>
          </div>
        ) : null}

        <div className="grid grid-cols-1 gap-4 lg:grid-cols-[minmax(0,0.85fr)_minmax(0,1.15fr)]">
          <div className="space-y-4 lg:sticky lg:top-20 lg:self-start">
            <div className="instrument min-w-0 rounded-sm p-4">
              <div className="mono text-[11px] text-mute">fix: expire sessions</div>
              <pre className="mono mt-3 overflow-x-auto text-[12px] leading-6 text-[#d9cbb3]">
{`migrations/001.sql
+ alter table users add column expires_at timestamptz;

src/auth/session.go
- func Session() {}
+ func Session() { panic("expired") }

src/ui/Button.tsx
+ import moment from "moment"`}
              </pre>
            </div>

            <div className="instrument rounded-sm p-4">
              <div className="mb-3 text-sm">Blast radius</div>
              <div className="grid grid-cols-2 gap-2">
                {ZONES.map((item) => (
                  <button
                    key={item.id}
                    type="button"
                    onClick={() => setZone(item.id)}
                    className={`rounded-sm border px-3 py-3 text-left ${
                      zone === item.id ? "border-signal bg-[#2a1c14]" : "border-line"
                    }`}
                  >
                    <div className="text-sm">{item.label}</div>
                    <div className={`mono mt-1 text-[11px] ${item.risk === "high" ? "text-fail" : "text-warn"}`}>
                      {item.risk} risk
                    </div>
                  </button>
                ))}
              </div>
              <p className="mono mt-3 text-[12px] text-mute">{active.files}</p>
            </div>
          </div>

          <div className="panel min-w-0 overflow-hidden rounded-sm">
            <div className="flex flex-wrap items-center justify-between gap-2 border-b border-line px-4 py-2">
              <div className="text-xs text-mute">Same brief, two readers</div>
              <div className="flex gap-1">
                <button
                  type="button"
                  onClick={() => setView("human")}
                  className={`rounded-sm px-2.5 py-1 text-xs ${view === "human" ? "tab-active" : "hairline text-mute"}`}
                >
                  Human PR view
                </button>
                <button
                  type="button"
                  onClick={() => setView("agent")}
                  className={`rounded-sm px-2.5 py-1 text-xs ${view === "agent" ? "tab-active" : "hairline text-mute"}`}
                >
                  Agent --json
                </button>
              </div>
            </div>
            {view === "human" ? (
              <article className="space-y-3 p-4 text-sm leading-6 md:p-5">
                <BriefMarkdown source={PR_BRIEF_MARKDOWN} />
              </article>
            ) : (
              <pre className="mono max-h-[640px] overflow-auto whitespace-pre p-4 text-[12px] leading-6">
                {PR_BRIEF_JSON}
              </pre>
            )}
          </div>
        </div>
      </div>
    </section>
  );
}

function BriefMarkdown({ source }: { source: string }) {
  return (
    <div className="space-y-1">
      {source.split("\n").map((line, i) => {
        if (line.startsWith("# ")) return <h3 key={i} className="display text-2xl">{line.slice(2)}</h3>;
        if (line.startsWith("## ")) return <h4 key={i} className="pt-3 text-base font-semibold">{line.slice(3)}</h4>;
        if (line.startsWith("### ")) return <h5 key={i} className="pt-2 text-sm font-semibold text-brass">{line.slice(4)}</h5>;
        if (line.startsWith("- [ ] ")) {
          return (
            <div key={i} className="flex gap-2 text-mute">
              <span className="mt-1 inline-block h-3.5 w-3.5 rounded-sm border border-line-strong" />
              <span>{line.slice(6)}</span>
            </div>
          );
        }
        if (line.startsWith("- ")) return <div key={i} className="break-words text-mute">{renderInline(line.slice(2))}</div>;
        if (!line.trim()) return <div key={i} className="h-2" />;
        return <p key={i}>{line}</p>;
      })}
    </div>
  );
}

function renderInline(text: string) {
  return text.split(/(`[^`]+`)/g).map((part, i) =>
    part.startsWith("`") ? (
      <code key={i} className="mono text-paper">
        {part.slice(1, -1)}
      </code>
    ) : (
      <span key={i}>{part}</span>
    ),
  );
}
