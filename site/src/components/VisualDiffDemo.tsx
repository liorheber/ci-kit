import { useMemo, useState } from "react";
import { STORY_CATALOG } from "../data";
import { ButtonCanvas } from "./ButtonCanvas";

const FILES = [
  {
    id: "Button.tsx",
    path: "src/ui/Button.tsx",
    stories: ["button--primary", "button--loading"],
  },
  {
    id: "tokens.css",
    path: "src/ui/tokens.css",
    stories: ["button--primary", "card--default", "dialog--confirm"],
  },
  {
    id: "Dialog.tsx",
    path: "src/ui/Dialog.tsx",
    stories: ["dialog--confirm", "dialog--form"],
  },
] as const;

export function VisualDiffDemo({ compact = false }: { compact?: boolean }) {
  const [fileId, setFileId] = useState<(typeof FILES)[number]["id"]>("Button.tsx");
  const [diffStats, setDiffStats] = useState({ changed: 0, ratio: 0 });
  const file = FILES.find((item) => item.id === fileId) ?? FILES[0];
  const selected = useMemo(() => new Set<string>(file.stories), [file]);
  const skipped = STORY_CATALOG.length - selected.size;

  const comment = `## Visual diff

1 of ${selected.size} target(s) differ from base.

Changed UI files: \`${file.path}\`

| Target | Status | Diff pixels | Mismatch |
| --- | --- | --- | --- |
${file.stories
  .map((id, index) =>
    index === 0
      ? `| \`${id}\` | fail | ${diffStats.changed} | ${(diffStats.ratio * 100).toFixed(3)}% |`
      : `| \`${id}\` | pass | 0 | 0.000% |`,
  )
  .join("\n")}`;

  return (
    <section id={compact ? undefined : "visual-diff"} className={compact ? "" : "border-t border-line py-16 md:py-24"}>
      <div className={compact ? "" : "mx-auto max-w-6xl px-4 sm:px-5"}>
        {!compact ? (
          <div className="mb-10 grid gap-6 md:grid-cols-[minmax(0,0.8fr)_minmax(0,1.2fr)] md:items-end">
            <h2 className="display text-4xl md:text-6xl">Scope the screenshot to the diff.</h2>
            <p className="max-w-[52ch] text-[15px] leading-7 text-mute">
              Click a changed file. The import graph lights only the stories that file can
              affect. The other {STORY_CATALOG.length - 2} stay dark. Chrome never opens them.
            </p>
          </div>
        ) : null}

        <div className="grid grid-cols-1 gap-4 lg:grid-cols-[minmax(0,0.92fr)_minmax(0,1.08fr)]">
          <div className="instrument min-w-0 rounded-sm p-4">
            <div className="mb-4 flex flex-wrap gap-2">
              {FILES.map((item) => (
                <button
                  key={item.id}
                  type="button"
                  onClick={() => setFileId(item.id)}
                  className={`mono rounded-sm px-2.5 py-1.5 text-xs ${
                    fileId === item.id ? "tab-active" : "hairline text-mute"
                  }`}
                >
                  {item.id}
                </button>
              ))}
            </div>

            <svg viewBox="0 0 520 210" className="mb-4 h-auto w-full" role="img" aria-label="Import graph from changed file to stories">
              <text x="8" y="28" fill="#b7ad9a" fontSize="11" fontFamily="Geist Mono Variable, monospace">
                changed file
              </text>
              <rect x="8" y="40" width="150" height="36" rx="2" fill="#ff5a1f" />
              <text x="20" y="63" fill="#12110e" fontSize="13" fontFamily="Geist Mono Variable, monospace">
                {file.id}
              </text>
              {file.stories.map((story, index) => {
                const y = 28 + index * 56;
                return (
                  <g key={story}>
                    <path
                      d={`M158 58 C 230 58, 250 ${y + 18}, 318 ${y + 18}`}
                      fill="none"
                      stroke="#ff5a1f"
                      strokeWidth="1.5"
                    />
                    <rect x="318" y={y} width="190" height="36" rx="2" fill="#f4efe4" />
                    <text x="330" y={y + 23} fill="#12110e" fontSize="12" fontFamily="Geist Mono Variable, monospace">
                      {story}
                    </text>
                  </g>
                );
              })}
            </svg>

            <div className="mb-2 flex flex-wrap items-baseline justify-between gap-2">
              <div className="text-sm">Storybook catalog</div>
              <div className="mono text-[11px] text-mute">
                {selected.size} lit, {skipped} dark, {STORY_CATALOG.length} total
              </div>
            </div>
            {compact ? (
              <div className="flex flex-wrap gap-1.5">
                {file.stories.map((id) => (
                  <div key={id} className="rounded-sm bg-signal px-2 py-1 text-[11px] text-ink">
                    {id}
                  </div>
                ))}
              </div>
            ) : (
              <div className="grid max-h-[220px] grid-cols-2 gap-1 overflow-auto sm:grid-cols-3">
                {STORY_CATALOG.map((id) => {
                  const on = selected.has(id);
                  return (
                    <div
                      key={id}
                      className={`truncate rounded-sm px-2 py-1.5 text-[11px] ${
                        on ? "bg-signal text-ink" : "border border-line text-[#8d8474]"
                      }`}
                    >
                      {id}
                    </div>
                  );
                })}
              </div>
            )}
          </div>

          <div className="space-y-4">
            <div className="instrument min-w-0 rounded-sm p-4">
              <div className="mb-3 flex items-baseline justify-between gap-3">
                <div className="text-sm">Pixel curtain</div>
                <div className="mono text-[11px] text-mute">{file.stories[0]}</div>
              </div>
              <ButtonCanvas onStats={setDiffStats} />
            </div>
            {!compact ? (
              <div className="panel overflow-hidden rounded-sm">
                <div className="border-b border-line px-4 py-2 text-xs text-mute">
                  Sticky pull request comment
                </div>
                <pre className="mono overflow-x-auto whitespace-pre-wrap p-4 text-[12px] leading-6">{comment}</pre>
              </div>
            ) : null}
          </div>
        </div>
      </div>
    </section>
  );
}
