import { gate } from "../lib";

export function Gauge({ score, warn, fail }: { score: number; warn: number; fail: number }) {
  const verdict = gate(score, fail, warn);
  return (
    <div className="review-gauge">
      <output className={`review-${verdict}`}>
        <strong>Risk score</strong>
        <span className="mono">{score.toFixed(3)}</span>
        {verdict}
      </output>
      <div className="review-track" aria-hidden="true">
        <span className="review-pass" style={{ width: `${warn * 100}%` }} />
        <span className="review-warn" style={{ width: `${(fail - warn) * 100}%` }} />
        <span className="review-fail" style={{ width: `${(1 - fail) * 100}%` }} />
        <i style={{ left: `${score * 100}%` }} />
      </div>
    </div>
  );
}
