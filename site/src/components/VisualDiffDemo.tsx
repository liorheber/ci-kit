import { useState } from "react";
import { STORY_CATALOG } from "../data";
import results from "../checkout.json";
import { Guide } from "./Guide";

const changes = [
  { file: "Button.tsx", stories: ["button--primary", "button--loading"] },
  { file: "Card.tsx", stories: ["card--default", "cart--empty"] },
  { file: "tokens.css", stories: ["button--primary", "card--default", "button--loading"] },
] as const;

type Story = keyof typeof results;
const captions: Record<Story, string> = {
  "button--primary": "The Checkout button changed from blue to green.",
  "button--loading": "The loading state looks exactly the same.",
  "card--default": "The product tile and border changed color.",
  "cart--empty": "The empty cart looks exactly the same.",
};
const modes = ["Split", "Before", "After", "Heatmap"] as const;
export const ratio = (id: Story) => ((100 * results[id].changed) / results[id].total).toFixed(2) + "%";

export function Screenshot({ story }: { story: Story }) {
  const [mode, setMode] = useState<(typeof modes)[number]>("Split");
  const [split, setSplit] = useState(63);
  const base = `/checkout/${story}`;
  const after = results[story].changed ? "head" : "base";
  const frame = mode === "Heatmap" ? "diff" : mode === "After" ? after : "base";

  return (
    <div className="demo-panel screenshot">
      <div className="demo-options" role="group" aria-label="Comparison mode">
        {modes.map((name) => (
          <button key={name} aria-pressed={mode === name} onClick={() => setMode(name)}>
            {name}
          </button>
        ))}
      </div>
      <div className="diff-preview">
        <img
          src={`${base}.${frame}.png`}
          alt={`${mode} view. ${captions[story]}`}
          loading="lazy"
          width="960"
          height="440"
        />
        {mode === "Split" && (
          <>
            <img
              src={`${base}.${after}.png`}
              alt=""
              loading="lazy"
              width="960"
              height="440"
              style={{ clipPath: `inset(0 0 0 ${split}%)` }}
            />
            <div className="split-line" style={{ left: split + "%" }} aria-hidden="true">
              <span>↔</span>
            </div>
            <div className="split-labels" aria-hidden="true">
              <span style={{ visibility: split < 20 ? "hidden" : "visible" }}>Base</span>
              <span style={{ visibility: split > 80 ? "hidden" : "visible" }}>PR</span>
            </div>
            <input
              type="range"
              value={split}
              min="0"
              max="100"
              aria-label="Compare before and after"
              aria-valuetext={`${split}% before, ${100 - split}% after`}
              onChange={(event) => setSplit(Number(event.target.value))}
            />
          </>
        )}
      </div>
      <p className="demo-hint">
        {mode === "Split"
          ? "Drag to compare Base and PR."
          : mode === "Heatmap"
            ? "ci-kit marks changed pixels in pink and ignores antialiasing by default."
            : captions[story]}
      </p>
    </div>
  );
}

export function VisualDiffDemo() {
  const [change, setChange] = useState<(typeof changes)[number]>(changes[0]);
  const [story, setStory] = useState<Story>(change.stories[0]);
  const { changed } = results[story];
  const failures = change.stories.filter((id) => results[id].changed).length;

  return (
    <>
      <div className="demo-grid visual">
        <div className="demo-panel">
          <h3>Sample change</h3>
          <div className="demo-options mono" role="group" aria-label="Sample file">
            {changes.map((item) => (
              <button
                key={item.file}
                aria-pressed={item === change}
                onClick={() => {
                  setChange(item);
                  setStory(item.stories[0]);
                }}
              >
                {item.file}
              </button>
            ))}
          </div>
          <p className="scope" aria-live="polite">
            <strong>
              {change.stories.length} of {STORY_CATALOG.length}
            </strong>{" "}
            stories checked · <strong>{failures}</strong> changed
          </p>
          <div className="story-map" aria-hidden="true">
            {STORY_CATALOG.map((id) => (
              <span key={id} title={id} className={change.stories.some((s) => s === id) ? "selected" : ""} />
            ))}
          </div>
          <div className="story-list" role="group" aria-label="Inspect a Storybook story">
            {change.stories.map((id) => (
              <button key={id} aria-pressed={story === id} onClick={() => setStory(id)}>
                <code>{id}</code>
                {results[id].changed ? <span className="mismatch">× {ratio(id)}</span> : <span>✓ Passed</span>}
              </button>
            ))}
          </div>
        </div>
        <Screenshot story={story} />
        <details>
          <summary>Preview PR comment</summary>
          <div className="pr-comment">
            <strong>Visual diff</strong>
            <p>
              {failures} of {change.stories.length} stories differ from base.
            </p>
            {change.stories.map((id) => (
              <p key={id}>
                <code>{id}</code> · {results[id].changed.toLocaleString("en-US")} px
              </p>
            ))}
          </div>
        </details>
      </div>
      <Guide
        topic="visual-diff"
        mood={changed ? "alert" : "happy"}
        message={
          captions[story] +
          (changed
            ? ` ci-kit counted ${changed.toLocaleString("en-US")} changed pixels. The default allowance is zero, so this check fails.`
            : " The check passes because ci-kit found no changed pixels.")
        }
      />
    </>
  );
}
