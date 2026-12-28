export function Arrow({ direction = "right" }: { direction?: "right" | "up" | "out" | "down" }) {
  return (
    <svg aria-hidden="true" width="1em" height="1em" viewBox="0 0 20 20" fill="none"
      stroke="currentColor" strokeWidth="1.9" strokeLinecap="round" strokeLinejoin="round">
      <path transform={`rotate(${{ right: 0, up: -90, out: -45, down: 90 }[direction]} 10 10)`} d="M3 10h14m-6-6 6 6-6 6" />
    </svg>
  );
}

export function DecisionIcon({ decision }: { decision: "review" | "rerun" | "fix" }) {
  return (
    <svg width="18" height="18" viewBox="0 0 20 20" fill="none" stroke="currentColor" strokeWidth="2" aria-hidden="true">
      {decision === "review" ? (
        <>
          <circle cx="8" cy="8" r="6" />
          <path d="M12 12l6 6" />
        </>
      ) : decision === "rerun" ? (
        <path d="M2 3v6h6M2 9a8 8 0 1 1 1 6" />
      ) : (
        <path d="M3 13 14 2l4 4L7 17H3zM11 5l4 4" />
      )}
    </svg>
  );
}

export function GitHub() {
  return (
    <svg aria-hidden="true" width="21" height="21" viewBox="0 0 16 16" fill="currentColor">
      <path d="M8 0C3.58 0 0 3.58 0 8a8 8 0 0 0 5.47 7.59c.4.07.55-.17.55-.39 0-.19-.01-.82-.01-1.49-2.01.37-2.53-.49-2.69-.94-.09-.23-.48-.94-.82-1.13-.28-.15-.68-.52-.01-.53.63-.01 1.08.58 1.23.82.72 1.21 1.87.87 2.33.66.07-.52.28-.87.51-1.07-1.78-.2-3.64-.89-3.64-3.95 0-.87.31-1.59.82-2.15-.08-.2-.36-1.02.08-2.12 0 0 .67-.21 2.2.82A7.65 7.65 0 0 1 8 3.85c.68 0 1.36.09 2 .27 1.53-1.04 2.2-.82 2.2-.82.44 1.1.16 1.92.08 2.12.51.56.82 1.27.82 2.15 0 3.07-1.87 3.75-3.65 3.95.29.25.54.73.54 1.48 0 1.07-.01 1.93-.01 2.2 0 .22.15.46.55.39A8 8 0 0 0 16 8c0-4.42-3.58-8-8-8Z"/>
    </svg>
  );
}

export function Coffee() {
  return (
    <svg aria-hidden="true" width="24" height="24" viewBox="0 0 18 18" shapeRendering="crispEdges">
      <path fill="currentColor" d="M1 6h13v1h3v1h1v4h-1v1h-3v1h-1v1h-1v1H3v-1H2v-1H1zm13 3v2h2V9z" fillRule="evenodd"/>
      <path fill="#ff9f24" d="M2 7h11v6h-1v1h-1v1H4v-1H3v-1H2z"/>
      <path fill="#ffdb53" d="M2 8h9v5H4v-1H2z"/>
      <path fill="#763831" d="M3 7h9v1H3z"/>
      <path fill="#fff" d="M3 9h1v3H3z"/>
      <path className="mug-steam" fill="currentColor" d="M5 1h1v2H5v2H4V3h1zm5 0h1v2h-1v2H9V3h1z"/>
    </svg>
  );
}

export const illustrations = {
  start: (
    <>
      <path d="M1 5h2V3h6v1h2v1h2V4h2V3h6v2h2v15h-8v1H9v-1H1z"/>
      <path fill="#438bf5" d="M2 6h20v13h-8v1h-4v-1H2z"/>
      <path fill="#a1dfff" d="M3 4h6v1h2v1h2V5h2V4h6v14h-7v1h-4v-1H3z"/>
      <path fill="#f4fbff" d="M4 4h5v1h2v12H9v-1H4zm9 1h2V4h5v12h-5v1h-2z"/>
      <path fill="#4784cd" d="M11 6h2v12h-2zM5 8h4v1H5zm0 3h4v1H5zm10 0h4v1h-4z"/>
      <path fill="#ff696c" d="M16 4h3v5h-1V8h-1v1h-1z"/>
    </>
  ),
  configuration: (
    <>
      <path d="M2 3h20v1h1v16h-1v1H2v-1H1V4h1z"/>
      <path fill="#7895c9" d="M2 4h20v16H2z"/>
      <path fill="#cadfff" d="M2 4h19v14H2z"/>
      <path fill="#f2fcff" d="M2 4h19v1H3v12H2z"/>
      <path d="M4 8h16v2H4zm0 6h16v2H4zM6 6h6v6H6zm7 6h6v6h-6z"/>
      <path fill="#ff8e35" d="M7 7h4v4H7z"/>
      <path fill="#ffdc72" d="M7 7h3v3H7z"/>
      <path fill="#04a69d" d="M14 13h4v4h-4z"/>
      <path fill="#5bf1bf" d="M14 13h3v3h-3z"/>
    </>
  ),
  agents: (
    <>
      <path d="M10 1h4v4h-1v2h7v1h1v3h2v6h-2v3h-1v1H4v-1H3v-3H1v-6h2V8h1V7h7V5h-1z"/>
      <path fill="#ff807e" d="M11 2h2v2h-2z"/>
      <path fill="#9781e1" d="M4 8h16v12H4zM2 12h1v4H2zm19 0h1v4h-1z"/>
      <path fill="#d3c7ff" d="M4 8h15v10H4z"/>
      <path fill="#fff" d="M4 8h14v1H5v6H4z"/>
      <path d="M7 10h10v1h1v5h-1v1H7v-1H6v-5h1z"/>
      <path fill="#78ffe1" d="M8 12h2v3H8zm6 0h2v3h-2z"/>
    </>
  ),
  search: (
    <>
      <path d="M6 2h8v1h2v2h2v2h1v6h-1v2h-1v1h2v2h2v2h1v2h-3v-1h-2v-2h-2v-2h-2v1H7v-1H5v-1H3v-2H2V6h1V4h2V3h1z"/>
      <path fill="#60bcff" d="M7 4h6v1h2v2h2v6h-2v2h-2v1H7v-1H5v-2H4V7h1V5h2z"/>
      <path fill="#cceeff" d="M7 4h6v1h2v6h-2v2H5V7h1V5h1z"/>
      <path fill="white" d="M8 6h3v1H9v2H7v2H6V8h2z"/>
      <path fill="#ffa546" d="M16 16h1v1h1v1h1v1h1v1h-2v-1h-1v-1h-1z"/>
    </>
  ),
  release: (
    <>
      <path d="M2 3h12v1h1v1h1v1h1v1h1v1h1v1h1v1h1v1h1v1h1v3h-1v1h-1v1h-1v1h-1v1h-1v1h-1v1h-1v1h-1v1h-3v-1h-1v-1h-1v-1H9v-1H8v-1H7v-1H6v-1H5v-1H4v-1H3v-1H2z"/>
      <path fill="#f46b78" d="M3 4h11v1h1v1h1v1h1v1h1v1h1v1h1v1h1v1h1v3h-1v1h-1v1h-1v1h-1v1h-1v1h-1v1h-1v1h-3v-1h-1v-1h-1v-1H9v-1H8v-1H7v-1H6v-1H5v-1H4v-1H3z"/>
      <path fill="#ffabb2" d="M3 4h11v1h1v1h1v1h1v1h1v1h1v1h1v1h1v2h-1v1h-1v1h-1v1h-1v1h-1v1h-1v1h-1v1h-2v-1h-1v-1h-1v-1H9v-1H8v-1H7v-1H6v-1H5v-1H4v-1H3z"/>
      <path fill="#fff1dc" d="M3 4h10v1H4v6H3z"/>
      <path d="M6 6h3v1h1v3H9v1H6v-1H5V7h1z"/>
      <path fill="white" d="M6 7h3v3H6z"/>
      <path fill="#ad2d4c" d="M14 10h2v2h2v2h-2v2h-2v-2h-2v-2h2z"/>
    </>
  ),
  "ci-doctor": (
    <>
      <path d="M8 2h8v1h1v3h4v1h1v1h1v11h-1v1h-1v1H3v-1H2v-1H1V8h1V7h1V6h4V3h1z"/>
      <path fill="#9883db" d="M8 3h8v3h-1V4H9v2H8z"/>
      <path fill="#8861d7" d="M3 7h18v1h1v11h-1v1H3v-1H2V8h1z"/>
      <path fill="#bd99ff" d="M3 7h17v1h1v9h-1v1H2V8h1z"/>
      <path fill="#edddff" d="M3 7h17v1H4v2H3z"/>
      <path fill="#774ac2" d="M3 13h18v1H3z"/>
      <path fill="white" d="M8 9h8v1h1v7h-1v1H8v-1H7v-7h1z"/>
      <path className="pulse" fill="#ab296a" d="M11 10h2v2h2v2h-2v2h-2v-2H9v-2h2z"/>
    </>
  ),
  "visual-diff": (
    <>
      <path d="M6 2h15v1h1v13h-1v1h-3v4h-1v1H2v-1H1V8h1V7h3V3h1z"/>
      <path fill="#7b98ff" d="M6 3h15v13h-3V8h-1V7H6z"/>
      <path fill="#ccdbff" d="M6 3h14v1H7v3H6z"/>
      <path fill="#fff" d="M2 8h15v13H2z"/>
      <path fill="#9aacd6" d="M2 20h15v1H2z"/>
      <path fill="#54caff" d="M3 9h13v10H3z"/>
      <path className="sun" fill="#fff58d" d="M12 10h3v3h-3z"/>
      <path fill="#119376" d="M3 16h1v-1h1v-1h1v-1h1v-1h2v1h1v1h1v1h1v1h1v3H3z"/>
      <path fill="#b9f59c" d="M3 16h1v-1h1v-1h1v-1h1v-1h2v1H8v1H7v1H6v1H5v1H3z"/>
      <path fill="#63d751" d="M9 19v-2h2v-1h1v-1h2v-1h2v5z"/>
    </>
  ),
  "lint": (
    <>
      <path d="M10 1h4v1h3v1h3v1h2v9h-1v2h-1v2h-2v2h-2v1h-2v1h-1v1h-2v-1h-1v-1H8v-1H6v-2H4v-2H3v-2H2V4h2V3h3V2h3z"/>
      <path fill="#1bb579" d="M10 2h4v1h3v1h3v1h1v8h-1v2h-1v1h-2v2h-2v1h-2v1h-2v-1H9v-1H7v-2H5v-1H4v-2H3V5h1V4h3V3h3z"/>
      <path fill="#63e898" d="M10 2h4v1h3v1h3v5h-1v3h-2v2h-2v1h-2v1h-2v1H8v-1H5v-1H4v-2H3V5h1V4h3V3h3z"/>
      <path fill="#c2ffbc" d="M4 5h3V4h3V3h4v1h-3v1H8v1H5v5H4z"/>
      <path className="check" d="M7 10h2v1h1v1h1v-1h1v-1h1V9h1V8h1V7h2v3h-1v1h-1v1h-1v1h-1v1h-1v1h-2v-1H9v-1H8v-1H7z"/>
    </>
  ),
  "test-check": (
    <>
      <path d="M7 1h10v1h1v2h3v3h-1v1h-2v2h3v3h-1v1h-2v2h3v3h-1v1h-2v2h-1v1H7v-1H6v-2H4v-1H3v-3h3v-2H4v-1H3v-3h3V8H4V7H3V4h3V2h1z"/>
      <path fill="#5a719c" d="M7 2h10v20H7z"/>
      <path fill="#8ba5ce" d="M7 2h10v1H8v19H7z"/>
      <path d="M10 3h4v1h1v4h-1v1h-4V8H9V4h1zm0 6h4v1h1v4h-1v1h-4v-1H9v-4h1zm0 6h4v1h1v4h-1v1h-4v-1H9v-4h1z"/>
      <path fill="#ff4b41" d="M10 4h4v4h-4z"/>
      <path fill="#ffc83d" d="M10 10h4v4h-4z"/>
      <path fill="#2ce08a" d="M10 16h4v4h-4z"/>
      <path fill="white" d="M10 4h2v1h-1v1h-1zm0 6h2v1h-1v1h-1zm0 6h2v1h-1v1h-1z"/>
    </>
  ),
  license: (
    <>
      <path d="M3 2h16v1h1v11h2v5h-2v4l-3-2-3 2v-3H3v-1H2V3h1z" />
      <path fill="#ffc65a" d="M3 3h16v16H3z" />
      <path fill="#fff6d1" d="M4 4h14v13H4z" />
      <path fill="#9f523a" d="M6 6h10v2H6zm0 4h7v1H6zm0 3h5v1H6z" />
      <path d="M14 11h6v1h1v1h1v5h-1v1h-2v1h-4v-1h-2v-1h-1v-5h1v-1h1z" />
      <path fill="#ed5d4b" d="M15 12h4v1h1v1h1v3h-1v1h-1v1h-4v-1h-1v-1h-1v-3h1v-1h1z" />
      <path fill="#ffbbb2" d="M15 13h3v1h-2v1h-2v-1h1z" />
    </>
  ),
  prove: (
    <>
      <path d="M3 2h7v2H9v8h1v2h1v2h1v5h-1v1H2v-1H1v-5h1v-2h1v-2h1V4H3zm11 0h7v2h-1v8h1v2h1v2h1v5h-1v1h-9v-1h-1v-5h1v-2h1v-2h1V4h-1z" />
      <path fill="#edffff" d="M5 4h3v9h1v2h1v2H3v-2h1v-2h1zm11 0h3v9h1v2h1v2h-7v-2h1v-2h1z" />
      <path fill="#2ad4ce" d="M4 15h5v2h2v4H2v-4h2z" />
      <path fill="#ffb059" d="M15 15h5v2h2v4h-9v-4h2z" />
      <path fill="#fff" d="M4 17h1v2H4zm11 0h1v2h-1z" />
    </>
  ),
  "pr-brief": (
    <>
      <path d="M5 2h15v1h1v1h1v5h-5v11h-1v1h-1v1H2v-1H1v-5h3V4h1z"/>
      <path fill="#ff994c" d="M17 4h1V3h2v1h1v4h-4zM2 17h10v3h1v1H3v-1H2z"/>
      <path fill="#ffd283" d="M5 4h1V3h11v1h-1v16h-1v1h-1v-1h-1v-4H5z"/>
      <path fill="#fff2b7" d="M6 4h9v12H6z"/>
      <path className="writing" fill="#a34b33" d="M7 6h7v1H7zm0 3h7v1H7zm0 3h5v1H7z"/>
      <path fill="#ffe196" d="M2 17h10v1H2z"/>
    </>
  ),
};

export function ToolIcon({ name }: { name: keyof typeof illustrations }) {
  return (
    <svg aria-hidden="true" width="48" height="48" viewBox="0 0 24 24" fill="currentColor" shapeRendering="crispEdges">
      {illustrations[name]}
    </svg>
  );
}

export function Terminal() {
  return (
    <svg aria-hidden="true" width="44" height="44" viewBox="0 0 22 22" fill="currentColor" shapeRendering="crispEdges">
      <path d="M2 2h18v1h1v16h-1v1H2v-1H1V3h1z"/>
      <path fill="#81c5ff" d="M2 3h18v4H2z"/>
      <path fill="#f8fbff" d="M3 4h2v2H3zm4 0h2v2H7z"/>
      <path fill="#374f79" d="M2 8h18v10H2z"/>
      <path fill="#7bffc6" d="M5 10h2v1h1v1h1v2H8v1H7v1H5v-2h1v-2H5z"/>
      <path className="prompt" fill="#7bffc6" d="M11 14h6v2h-6z"/>
    </svg>
  );
}

export function Heart() {
  return (
    <svg className="heart" aria-hidden="true" width="36" height="36" viewBox="0 0 18 18" fill="currentColor" shapeRendering="crispEdges">
      <path d="M3 2h4v1h1v1h2V3h1V2h4v1h1v1h1v5h-1v1h-1v1h-1v1h-1v1h-1v1h-1v1h-1v1H8v-1H7v-1H6v-1H5v-1H4v-1H3v-1H2V9H1V4h1V3h1z"/>
      <path fill="#e63940" d="M3 3h4v1h1v1h2V4h1V3h4v1h1v5h-1v1h-1v1h-1v1h-1v1h-1v1h-1v1H8v-1H7v-1H6v-1H5v-1H4v-1H3V9H2V4h1z"/>
      <path fill="#ff7462" d="M3 3h4v1h1v1h2V4h1V3h3v5h-1v1h-1v1h-1v1h-1v1H7v-1H5v-1H4V9H3z"/>
      <path fill="white" d="M4 5h2v2H4z"/>
    </svg>
  );
}

const statusIcons = {
  failed: { shade: "#b12b40", face: "#f44e50", shine: "#ffaba1",
    mark: "M5 5h2v1h1v1h1v1h2V7h1V6h1V5h2v2h-1v1h-1v1h-1v1h1v1h1v1h1v2h-2v-1h-1v-1h-1v-1H9v1H8v1H7v1H5v-2h1v-1h1v-1h1V9H7V8H6V7H5z" },
  rerun: { shade: "#2053ae", face: "#438bf5", shine: "#a1dfff",
    mark: "M4 4h2v2h1V5h2V4h4v1h2v2h1v5h-1v2h-2v1H8v-1H6v-2h3v1h3v-1h1v-1h1V8h-1V7h-1V6H9v1H8v1h2v2H4z" },
  passed: { shade: "#0a8069", face: "#0bb287", shine: "#84efc7",
    mark: "M4 9h3v2h2V9h2V7h2V5h3v3h-2v2h-2v2h-2v2H7v-1H6v-1H4z" },
};

export function StatusIcon({ status }: { status: keyof typeof statusIcons }) {
  const { shade, face, shine, mark } = statusIcons[status];
  return (
    <svg className={status === "failed" ? "failed-icon" : undefined} aria-hidden="true" viewBox="0 0 20 20" shapeRendering="crispEdges">
      <path fill="currentColor" d="M5 0h10v1h2v2h2v2h1v10h-1v2h-2v2h-2v1H5v-1H3v-2H1v-2H0V5h1V3h2V1h2z"/>
      <path fill={shade} d="M5 1h10v1h2v2h1v1h1v10h-2v2h-2v2H5v-2H3v-2H1V5h1V4h2V2h1z"/>
      <path fill={face} d="M5 1h10v1h2v2h1v9h-1v2h-2v1H5v-1H3v-2H1V5h1V4h2V2h1z"/>
      <path fill={shine} d="M5 1h10v1H5zM3 3h2V2H3zM2 4h1v3H2z"/>
      <path fill="white" d={mark}/>
    </svg>
  );
}
