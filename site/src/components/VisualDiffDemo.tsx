import { Coast } from "./ToolScene";
import { useRef, useState } from "react";
import report from "../checkout.json";
import { Guide } from "./Guide";
import "./visual-demo.css";

const [pair] = report.results;
const png = (file: string) => "/checkout/" + file;
const pixels = (n: number) => n.toLocaleString("en-US") + " px";
const regions = pair.regions.map((region) => ({
  ...region,
  name: region.shift ? "Pay now button" : "Order total",
  change: region.shift ? `${region.shift.dx} px right` : "$60 → $54",
  share: ((100 * region.diff_pixels) / pair.diff_pixels).toFixed(1) + "%",
}));
type Region = (typeof regions)[number];

function FocusCrop() {
  const zoom = useRef<HTMLDialogElement>(null);
  const labels = ["Base", "Head", "Diff"];
  return (
    <div className="vd-crop">
      {/* The CLI makes gray context translucent. Show it at full opacity for contrast. */}
      <svg width="0" height="0" aria-hidden="true">
        <filter id="vd-contrast" colorInterpolationFilters="sRGB">
          <feComponentTransfer>
            <feFuncA type="linear" slope="3.2" />
          </feComponentTransfer>
        </filter>
      </svg>
      <div className="vd-heading">
        <h4>Focus crop</h4>
      </div>
      <button
        className="vd-enlarge"
        aria-haspopup="dialog"
        onClick={() => zoom.current?.showModal()}
      >
        <span>Enlarge crop</span>
        {labels.map((name, index) => (
          <span key={name}>
            {name}
            <img
              src={png(pair.focus_png)}
              width="241"
              height="126"
              alt=""
              style={{ objectPosition: index * 50 + "%" }}
            />
            <span>{["$60", "$54", "36 px →"][index]}</span>
          </span>
        ))}
      </button>
      <p className="demo-hint">The crop centers on the largest change.</p>
      <dialog ref={zoom} className="vd-zoom" aria-label="Enlarged focus crop">
        <div className="vd-heading">
          <h4>Focus crop</h4>
          <button className="dialog-close" aria-label="Close" onClick={() => zoom.current?.close()}>×</button>
        </div>
        {labels.map((name, index) => (
          <div key={name}>
            <strong>{name}</strong>
            <img
              src={png(pair.focus_png)}
              style={{ objectPosition: index * 50 + "%", filter: index === 2 ? "url(#vd-contrast)" : undefined }}
              width="241"
              height="126"
              alt={["$60 total", "$54 total, Pay now shifted right", "Pink marks the changed total and button"][index]}
            />
          </div>
        ))}
      </dialog>
    </div>
  );
}

function Viewer({
  region,
  compare,
  setCompare,
}: {
  region: Region;
  compare: boolean;
  setCompare: (enabled: boolean) => void;
}) {
  const [split, setSplit] = useState(52);
  const mid = region.y + region.height / 2;
  return (
    <div className="demo-panel vd-viewer">
      <div className="demo-options segments" role="group" aria-label="Screenshot view">
        <button aria-pressed={!compare} onClick={() => setCompare(false)}>
          Full diff
        </button>
        <button aria-pressed={compare} onClick={() => setCompare(true)}>
          Base ↔ Head
        </button>
      </div>
      <div className="vd-frame">
        <img
          src={png(compare ? pair.base_png : pair.diff_png)}
          style={compare ? undefined : { filter: "url(#vd-contrast)" }}
          width={pair.width}
          height={pair.height}
          alt={
            compare
              ? "Base and head checkout. The price drops from $60 to $54 and Pay now moves 36 pixels right."
              : "Full diff. Most pink pixels surround the button. A smaller cluster marks the total."
          }
        />
        {compare ? (
          <>
            <img
              src={png(pair.head_png)}
              alt=""
              width={pair.width}
              height={pair.height}
              style={{ clipPath: `inset(0 0 0 ${split}%)` }}
            />
            <div className="vd-sides" aria-hidden="true">
              <span hidden={split < 20}>Base</span>
              <span hidden={split > 80}>Head</span>
            </div>
            <div className="vd-handle" style={{ left: split + "%" }} aria-hidden="true">
              <span>↔</span>
            </div>
            <input
              type="range"
              min="0"
              max="100"
              value={split}
              aria-label="Compare base and head"
              aria-valuetext={`${split}% base, ${100 - split}% head`}
              onChange={(event) => setSplit(Number(event.target.value))}
            />
          </>
        ) : (
          <svg aria-hidden="true" viewBox={`0 0 ${pair.width} ${pair.height}`}>
            <g stroke="currentColor" strokeWidth="2" fill="none">
              <rect x={region.x - 7} y={region.y - 7} width={region.width + 14} height={region.height + 14} rx="6" />
              <path d={`M${region.x + region.width + 7} ${mid} H264`} strokeDasharray="4 3" />
            </g>
            <circle cx="264" cy={mid} r="4" fill="currentColor" />
            <text x="278" y={mid - 4} fill="currentColor">
              {region.change}
            </text>
            <text x="278" y={mid + 19}>
              {region.share} of diff
            </text>
          </svg>
        )}
      </div>
      <div className="vd-caption" aria-live="polite">
        <strong>
          {compare
            ? "Drag left to reveal the new price"
            : region.shift
              ? "Pay now moved 36 px right · $60 → $54"
              : "Total changed from $60 to $54"}
        </strong>
        <p className="demo-hint">
          {compare ? (
            "Use arrow keys to adjust. Home shows the head and End shows the base."
          ) : (
            <>
              <span className="vd-legend">
                <span>
                  <i className="vd-key" /> Pink · counted
                </span>
                <span>
                  <i className="vd-key aa" /> Yellow · excluded
                </span>
              </span>
            </>
          )}
        </p>
      </div>
    </div>
  );
}

export function VisualDiffDemo() {
  const [selected, setSelected] = useState(regions[0]);
  const [compare, setCompare] = useState(false);
  return (
    <>
      <div className="demo-grid vd-demo">
        <div className="demo-panel vd-report">
          <div className="vd-heading">
            <h3>Checkout example</h3>
            <span>Fail · {pixels(report.max_diff_pixels)} limit</span>
          </div>
          <p>
            <strong>{pair.diff_pixels.toLocaleString("en-US")} changed pixels</strong>
            {" · "}
            {(100 * pair.mismatch_ratio).toFixed(3)}%
          </p>
          <p className="demo-hint">{pair.ignored_aa_pixels} anti-aliased pixels excluded</p>
          <div className="vd-regions choice-list" role="group" aria-label="Inspect changed regions">
            {regions.map((region) => (
              <button
                key={region.name}
                aria-pressed={selected === region}
                onClick={() => {
                  setSelected(region);
                  setCompare(false);
                }}
              >
                <strong className="choice-label">{region.name}</strong>
                <strong>{pixels(region.diff_pixels)}</strong>
                <span>{region.change}</span>
                <span>{region.share}</span>
              </button>
            ))}
          </div>
          <p className="demo-hint" role="status">
            {selected.name} · {selected.width} × {selected.height} at ({selected.x}, {selected.y})
          </p>
          <FocusCrop />
        </div>
        <Viewer region={selected} compare={compare} setCompare={setCompare} />
        <Coast compare={compare} />
      </div>
      <Guide
        topic="visual-diff"
        mood={selected.shift ? "alert" : "curious"}
        message={
          selected.shift
            ? "Only isolated, exact translations get a shift. Check the button spacing, then capture checkout again at the same viewport."
            : "The 10% loyalty discount explains $54. Check that other customers still see $60, then compare both states again."
        }
      />
    </>
  );
}
