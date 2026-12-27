import type { ReactNode } from "react";
import type { Tool } from "../examples";
import "./tool-scene.css";

// Keep the moving sprites in the same coordinate space as the painted terrain.
export function ToolScene({ tool, children }: { tool: Tool["name"]; children: ReactNode }) {
  return (
    <div className="tool-scene" data-scene={tool} aria-hidden="true">
      <div className="scene-clouds" />
      <svg className="scene-ground" viewBox="0 0 2172 724" fill="white" shapeRendering="crispEdges">
        {children}
      </svg>
    </div>
  );
}

export function Coast({ compare }: { compare: boolean }) {
  return (
    <ToolScene tool="visual-diff">
      <path className="water-glint" d="M158 635h54v4h-54zm833 22h66v4h-66zm281 37h80v4h-80zm625-71h60v4h-60z" />
      <path className="water-glint" d="M450 699h44v4h-44zm507-78h32v4h-32zm210 24h69v4h-69zm343 53h45v4h-45z" />
      <path className="water-glint" d="M233 652h55v4h-55zm599 53h64v4h-64zm313-90h52v4h-52zm720 34h58v4h-58z" />
      {[645, 1527].map((x, i) => (
        <g key={x} transform={`translate(${x} 516)`}>
          <path className="coast-light" fill="#fff99e" d="M-28 -6h56V6h-56zM-5 -24H5v48H-5z" />
          {!compare && (
            <path
              d="M-56 -45h18m-18 0v18M56 -45H38m18 0v18M-56 110h18m-18 0V92M56 110H38m18 0V92"
              fill="none" stroke={i ? "#1355bc" : "#ce2556"} strokeWidth="5"
            />
          )}
        </g>
      ))}
    </ToolScene>
  );
}

function GardenBug({ fixed }: { fixed: boolean }) {
  return (
    <g className={fixed ? "garden-flower" : "garden-bug"} fill="#101d37">
      <path fill="#408b36" d="M1 13h16v1H1z" />
      {fixed ? (
        <>
          <path fill="#006e53" d="M8 6h2v5h2V9h4v2h-2v1h-4v2H8v-2H5v-1H3V9h3v1h2z" />
          <path fill="#fffef2" d="M7 0h4v3h3v4h-3v3H7V7H4V3h3z" />
          <path fill="#ffab16" d="M7 3h4v4H7z" />
        </>
      ) : (
        <>
          <path d="M3 4h2V3h6v1h2v2h3v1h1v5H2v-1H1V7h1V5h1zM13 4V2h-1V1h2v3zm2 1V3h1V2h2v2h-2v1z" />
          <path fill="#ee3b38" d="M3 6h1V5h2V4h4v1h2v2h-1v3H2V8h1z" />
          <path fill="#ff9980" d="M5 5h4v1H5z" />
          <path d="M4 7h2v2H4zm4-1h2v2H8zM3 12h2v2H3zm5 0h2v2H8zm5 0h2v2h-2z" />
          <path fill="white" d="M14 7h2v2h-2z" />
        </>
      )}
    </g>
  );
}

export function Garden({ removed, updated }: { removed: boolean; updated: boolean }) {
  return (
    <ToolScene tool="lint">
      <g transform="translate(810 626) scale(5)"><GardenBug fixed={removed} /></g>
      <g transform="translate(1362 626) scale(-5 5)"><GardenBug fixed={updated} /></g>
    </ToolScene>
  );
}

export function Railway({ stop }: { stop: number }) {
  return (
    <ToolScene tool="pr-brief">
      <g className="review-train" style={{ transform: `translateX(${(stop - 1) * 18}%)` }}>
        <g transform="translate(918 526) scale(5)" fill="#101d37">
          {[0, 22].map((x) => (
            <g key={x} transform={`translate(${x} 0)`}>
              <path d="M0 5h20v9h2v1H0zM2 15h4v2H2zm12 0h4v2h-4z" />
              <path fill="#ffd261" d="M1 6h18v7H1z" />
              <path fill="#bd4834" d="M1 12h18v2H1z" />
              <path fill="#284980" d="M2 7h4v4H2zm6 0h4v4H8zm6 0h4v4h-4z" />
              <path fill="#bbecff" d="M2 7h3v2H2zm6 0h3v2H8zm6 0h3v2h-3z" />
            </g>
          ))}
          <path d="M43 2h12v2h-1v3h5V5h-1V3h6v2h-1v2h2v2h1v4h2v2h-3v2h-4v-2h-3v2H45v-2h-1V4h-1z" />
          <path fill="#e44434" d="M45 4h8v4h10v4H45zm0 9h20v1H45z" />
          <path fill="#ffbf3e" d="M45 10h18v1H45zm19-1h1v2h-1zM59 3h4v1h-4z" />
          <path fill="#bbecff" d="M46 5h5v3h-5z" />
          <path fill="#7998b4" d="M47 14h2v2h-2zm7 0h2v2h-2zm8 1h2v1h-2z" />
          {[0, 1, 2].map((n) => (
            <path key={n} className="train-steam" fill="white" d="M59 0h4v2h-4z" />
          ))}
        </g>
      </g>
    </ToolScene>
  );
}

export function Spaceport({ ready }: { ready: boolean }) {
  return (
    <ToolScene tool="release">
      <path className="tower-lights" fill="#ff4d42" d="M566 488h13v10h-13zm1029 0h13v10h-13z" />
      <g className="release-rocket" data-ready={ready}>
        <g transform="translate(1036 470) scale(5)" fill="#101d37">
          {ready && (
            <g className="rocket-flame">
              <path fill="#ff7432" d="M6 33h8v6h-1v3h-2v4H9v-4H7v-3H6z" />
              <path fill="#ffe776" d="M8 33h4v6h-1v2H9v-2H8z" />
            </g>
          )}
          <path d="M9 0h2v2h2v3h2v4h1v11h2v3h2v11h-3v-2h-2v-2h-1v4H6v-4H5v2H3v2H0V23h2v-3h2V9h1V5h2V2h2z" />
          <path className="rocket-trim" fill="#e8464b" d="M9 2h2v2h1v2h2v3H6V6h2V4h1zM1 24h2v-3h2v8H3v2H1zm14-3h2v3h2v7h-2v-2h-2zM5 25h10v3H5z" />
          <path fill="white" d="M5 10h10v15H5z" />
          <path fill="#a8c8e6" d="M13 10h2v15h-2zM7 30h6v2H7z" />
          <path d="M8 12h4v1h2v6h-2v1H8v-1H6v-6h2z" />
          <path fill="#50c4ff" d="M8 14h4v4H8z" />
          <path fill="white" d="M8 14h2v2H8z" />
        </g>
      </g>
    </ToolScene>
  );
}
