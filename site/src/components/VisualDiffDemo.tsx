import { useMemo, useState } from "react";
import { SELECTED_STORIES, STORY_CATALOG } from "../data";
import { ButtonCanvas } from "./ButtonCanvas";

export function VisualDiffDemo() {
  const [scoped, setScoped] = useState(true);
  const [diffStats, setDiffStats] = useState({ changed: 0, ratio: 0 });
  const selected = useMemo(
    () => new Set(scoped ? SELECTED_STORIES : STORY_CATALOG),
    [scoped],
  );
  const skipped = STORY_CATALOG.length - selected.size;

  const comment = `## Visual diff

1 of 2 target(s) differ from base.

Changed UI files: \`src/ui/Button.tsx\`

| Target | Status | Diff pixels | Mismatch |
| --- | --- | --- | --- |
| \`button--primary\` | fail | ${diffStats.changed} | ${(diffStats.ratio * 100).toFixed(3)}% |
| \`button--loading\` | pass | 0 | 0.000% |`;

  return (
    <section id="visual-diff" className="border-t border-line py-20">
      <div className="mx-auto max-w-6xl px-4 sm:px-5">
        <div className="max-w-2xl">
          <h2 className="text-3xl font-semibold tracking-tight md:text-4xl">
            visual-diff captures only the stories the PR can change
          </h2>
          <p className="mt-4 max-w-[65ch] text-[15px] leading-7 text-mute">
            A pull request that edits <span className="mono text-paper">Button.tsx</span> walks
            the import graph, selects <span className="mono text-paper">button--primary</span> and{" "}
            <span className="mono text-paper">button--loading</span>, and skips the rest of the
            Storybook catalog. Chrome screenshots base and head. Pure Go pixel math writes the
            artifacts and the sticky comment.
          </p>
        </div>

        <div className="mt-10 grid grid-cols-1 gap-4 lg:grid-cols-[minmax(0,0.9fr)_minmax(0,1.1fr)]">
          <div className="panel min-w-0 rounded-2xl p-4 md:p-5">
            <div className="mb-4 flex flex-wrap items-center justify-between gap-3">
              <div>
                <div className="text-sm font-medium">Changed file</div>
                <div className="mono mt-1 text-xs text-mute">src/ui/Button.tsx</div>
              </div>
              <button
                type="button"
                onClick={() => setScoped((v) => !v)}
                className="hairline rounded-md px-2.5 py-1 text-xs text-mute"
              >
                {scoped ? "Show --all" : "Scope to diff"}
              </button>
            </div>

            <pre className="mono mb-4 overflow-x-auto rounded-lg bg-ink p-3 text-[12px] leading-6">
{`@@ -12,7 +12,9 @@ export function Button() {
-  return <button className="px-3 py-2">Save changes</button>
+  return (
+    <button className="px-4 py-2.5" disabled={pending}>
+      {pending ? "Saving" : "Save changes"}
+    </button>
+  )
 }`}
            </pre>

            <div className="mb-3 flex flex-wrap items-baseline justify-between gap-2">
              <div className="text-sm font-medium">Storybook catalog</div>
              <div className="mono text-[11px] text-mute">
                {selected.size} selected, {skipped} skipped, {STORY_CATALOG.length} total
              </div>
            </div>
            <div className="grid max-h-[280px] grid-cols-2 gap-1.5 overflow-auto pr-1 sm:grid-cols-3">
              {STORY_CATALOG.map((id) => {
                const on = selected.has(id);
                return (
                  <div
                    key={id}
                    className={`truncate rounded-md px-2 py-1.5 text-[11px] ${
                      on
                        ? "bg-lime text-ink"
                        : "border border-line text-[#c5cbbd]"
                    }`}
                    title={id}
                  >
                    {id}
                  </div>
                );
              })}
            </div>
          </div>

          <div className="space-y-4">
            <div className="panel min-w-0 rounded-2xl p-4 md:p-5">
              <div className="mb-3 text-sm font-medium">button--primary vs head</div>
              <ButtonCanvas onStats={setDiffStats} />
            </div>
            <div className="panel overflow-hidden rounded-2xl">
              <div className="border-b border-line px-4 py-2 text-xs text-mute">
                Sticky GitHub pull request comment
              </div>
              <pre className="mono overflow-x-auto whitespace-pre-wrap p-4 text-[12px] leading-6 text-paper">
                {comment}
              </pre>
            </div>
          </div>
        </div>
      </div>
    </section>
  );
}
