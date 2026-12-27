import { useContext } from "react";
import { AskKit } from "./Guide";
import { illustrations } from "./Icons";
import type { Tool } from "../examples";
import "./sprites.css";

// A lifted paw reveals the row of keys underneath it. Keep the keys fixed
// to the keyboard while the toes curl and come back down on the next key.
function Typing() {
  return (
    <g fill="#0c1034">
      <g className="far-paw">
        <path d="M1342 552h62v20h4v13h-64z" />
        <path fill="#293e60" d="M1344 575h59v9h-59z" />
        <path fill="#8ab5df" d="M1344 574h16v6h-16zm23 0h15v6h-15zm22 0h14v6h-14z" />
        <g className="paw-lift">
          <path d="M1331 543h7v-9h8v-7h9v-8h21v-6h13v7h8v7h8v8h6v23h-7v9h-17v6h-43v-7h-7v-11h-6z" />
          <path fill="#291933" d="M1337 543h7v-8h8v-8h29v-7h8v6h9v8h8v21h-9v6h-16v6h-33v-6h-11z" />
          <path fill="#47293b" d="M1337 543h7v-8h8v-8h34v6h8v9h-8v6h-12v7h-10v6h-13v-7h-14z" />
          <path fill="#98543f" d="M1345 535h7v8h-7zm9-8h20v6h-20z" />
          <path fill="#db8a50" d="M1354 527h7v6h-7z" />
          <path d="M1345 549h7v19h-7zm16 5h7v14h-7zm7-6h6v6h-6z" />
        </g>
      </g>
      <g className="near-paw">
        <path fill="#ce3631" d="M1474 556h28v32h-28z" />
        <path d="M1423 560h41v15h38v19h-14v8h-35v-4h-25z" />
        <path fill="#284467" d="M1427 581h69v12h-69z" />
        <path fill="#80acd9" d="M1429 581h15v7h-15zm22 0h16v7h-16zm24 0h18v7h-18z" />
        <path fill="#b2dffc" d="M1451 581h9v7h-9z" />
        <g className="paw-lift">
          <path d="M1419 552h7v-8h7v-9h10v-7h9v-7h24v7h13v6h9v9h5v15h-6v8h-9v6h-19v8h-38v-7h-12z" />
          <path fill="#2b1935" d="M1426 553h7v-10h8v-8h11v-7h25v6h12v7h8v15h-8v6h-20v6h-9v6h-24v-7h-10z" />
          <path fill="#482c3f" d="M1426 553h7v-10h8v-8h11v-7h22v7h10v10h-9v9h-10v7h-11v6h-17v-6h-11z" />
          <path fill="#98543f" d="M1433 544h8v7h-8zm10-9h9v8h-9zm9-7h13v7h-13z" />
          <path fill="#e49d61" d="M1433 544h7v7h-7zm10-9h6v7h-6z" />
          <path d="M1433 558h7v16h-7zm7-7h6v7h-6zm10 11h6v15h-6zm6-6h7v6h-7z" />
        </g>
      </g>
    </g>
  );
}

function ListeningEar() {
  return (
    <g className="listening-ear">
      <path fill="#9fe5fd" d="M1530 194h85v38h-85z" />
      <path fill="#0c1034" d="M1531 231h16v-7h18v-7h18v-7h29v8h12v15h7v20h-8v27h-13v-31h-39v-7h-40z" />
      <path fill="#301d37" d="M1537 238h14v-7h18v-7h18v-7h23v7h7v12h7v17h-8v31h-25v-31h-13v-6h-41z" />
      <path fill="#532d3a" d="M1537 238h13v-7h19v-7h18v-7h15v6h7v10h-7v14h-9v-7h-20v8h-14v8h-10v-8h-12z" />
      <path fill="#bd6442" d="M1537 238h15v-7h18v-7h17v-7h15v6h-13v7h-17v7h-17v6h-18z" />
      <path fill="#faac5e" d="M1552 231h8v6h-8zm35-14h8v6h-8z" />
      <path fill="#f5d1cc" d="M1550 271h8v-10h10v-8h12v-7h14v17h-8v18h-29v-6h-7z" />
      <path fill="#fff7e9" d="M1550 276h10v-7h10v-7h12v7h-8v8h-11v9h-13z" />
      <path fill="#4c2a3c" d="M1594 246h7v42h-14v-23h7z" />
    </g>
  );
}

function Glance() {
  return (
    <g className="glance">
      <path fill="#ff782b" d="M1359 385h30v38h-30zM1445 385h40v44h-40z" />
      <path fill="#fff6e9" d="M1445 428h41v8h-41z" />
      <path fill="#0c1034" d="M1355 388h7v-7h14v7h6v28h-6v6h-14v-6h-7zm84 0h8v-7h21v7h7v29h-7v8h-21v-8h-8z" />
      <path fill="#392039" d="M1447 417h21v8h-21zm-85-1h14v6h-14z" />
      <path fill="#fffbf0" d="M1361 388h10v12h-10zm85 0h12v12h-12z" />
    </g>
  );
}

function Butterfly() {
  return (
    <g className="butterfly">
      <g transform="scale(4)" fill="#17233b">
        <g className="wings-open">
          <path d="M0 0h3v1h2v2h2v4H6v3H2V8H1V5H0zM13 0h-3v1H8v2H7v4h1v3h4V8h1V5h1V0z" />
          <path fill="#ffab1c" d="M1 1h2v1h1v1h1v3H3V5H2V4H1zM13 1h-2v1h-1v1H9v3h2V5h1V4h1zM3 7h2v2H3zm6 0h2v2H9z" />
          <path fill="#fff987" d="M2 2h2v2H2zm8 0h2v2h-2z" />
        </g>
        <g className="wings-mid">
          <path d="M2-1h2v1h1v1h1v3h2V1h1V0h1v-1h2v6h-1v4H3V5H2z" />
          <path fill="#ffb927" d="M3 0h1v2h1v3H4V4H3zM11 0h-1v2H9v3h1V4h1zM4 6h2v2H4zm4 0h2v2H8z" />
        </g>
        <g className="wings-folded">
          <path d="M4-2h2v2h2v-2h2v8H9v3H5V6H4z" />
          <path fill="#ffca28" d="M5 0h1v5H5zm3 0h1v5H8z" />
        </g>
        <path d="M6 3h2v6H6zM5 2h1v1H5zm3 0h1v1H8z" />
      </g>
    </g>
  );
}

export function Landscape({ tool, reply }: { tool: Tool; reply?: string }) {
  const ask = useContext(AskKit);
  return (
    <div className="landscape">
      <img src="/fox.webp" alt="A pixel art fox coding on a hilltop with a mug of coffee" fetchPriority="high" />
      {/* Keep the sprite coordinates in the illustration's native pixel grid at every crop. */}
      <svg aria-hidden="true" viewBox="0 0 1983 793" preserveAspectRatio="none" shapeRendering="crispEdges">
        <ListeningEar />
        <g className="coding">
          <Glance />
          <Typing />
        </g>
        <g className="blink">
          <path fill="#ff7b2c" d="M1361 395h7v-9h17v8h6v30h-30zM1445 394h7v-8h24v8h9v35h-40z" />
          <path fill="#fff5e3" d="M1445 428h41v8h-41z" />
          <path fill="#151333" d="M1360 408h6v-6h17v6h7v9h-9v-6h-13v6h-8zM1446 408h8v-6h22v6h8v9h-10v-6h-19v6h-9z" />
        </g>
        <path className="cursor-mask" fill="#243e65" d="M1209 544h42v14h-42z"/>
        {tool.name !== "ci-doctor" && (
          <g transform="translate(1202 527) skewX(15)">
            <path fill="#243e65" d="M-54 -40h108v80H-54z" />
            <g transform="translate(-36 -36) scale(3)" fill="currentColor">{illustrations[tool.name]}</g>
          </g>
        )}
        {/* The laptop previews each hero action on hover and keyboard focus. */}
        <g className="laptop-preview" transform="translate(1202 527) skewX(15)">
          <path fill="#243e65" d="M-54 -40h108v80H-54z" />
          <g className="laptop-paper">
            <path fill="#85dfff" d="M-26 -28h40v6h-34v42h-6z" />
            <path fill="white" d="M-14 -16h38v46h-38z" />
            <path fill="#316598" d="M-8 -8h24v5H-8zm0 10h24v5H-8zm0 10H9v5H-8z" />
          </g>
          <g className="laptop-log" fill="#ff8888">
            <path d="M-37 -18h6v6h6v6h6v-6h6v-6h6v6h-6v6h-6v6h6v6h6v6h-6V6h-6V0h-6v6h-6v6h-6V6h6V0h6v-6h-6v-6h-6z" />
            <path fill="#c1e9ff" d="M3 -18h36v6H3zM3 -6h24v6H3zM3 6h32v6H3z" />
          </g>
        </g>
        <g fill="white">
          <path className="steam" d="M1568 549v-12h-6v-12h6v-11h7v13h-6v8h6v14z" />
          <path className="steam delayed" d="M1584 551v-10h6v-9h-6v-10h6v8h6v13h-6v8z" />
        </g>
        <Butterfly />
      </svg>
      <button className="fox-hotspot" onClick={() => ask?.()} aria-label="Ask Kit about ci-kit">
        <span>Ask Kit</span>
      </button>
      {reply && <span className="fox-reply" aria-hidden="true">{reply}</span>}
    </div>
  );
}
