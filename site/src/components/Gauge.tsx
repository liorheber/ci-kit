export function Gauge({
  score,
  warn,
  fail,
}: {
  score: number;
  warn: number;
  fail: number;
}) {
  const clamped = Math.max(0, Math.min(1, score));
  const angle = -120 + clamped * 240;
  const verdict = score >= fail ? "fail" : score >= warn ? "warn" : "pass";
  const color = verdict === "fail" ? "#ff6a4a" : verdict === "warn" ? "#e2b15a" : "#8fbf6a";

  function tick(value: number) {
    const a = ((-120 + value * 240) * Math.PI) / 180;
    const x1 = 120 + Math.cos(a) * 78;
    const y1 = 118 + Math.sin(a) * 78;
    const x2 = 120 + Math.cos(a) * 92;
    const y2 = 118 + Math.sin(a) * 92;
    return { x1, y1, x2, y2 };
  }

  const warnTick = tick(warn);
  const failTick = tick(fail);
  const needle = ((angle * Math.PI) / 180);
  const nx = 120 + Math.cos(needle) * 70;
  const ny = 118 + Math.sin(needle) * 70;

  return (
    <div className="flex flex-col items-center">
      <svg viewBox="0 0 240 150" className="h-auto w-full max-w-[280px]" role="img" aria-label={`Score ${score.toFixed(3)}, ${verdict}`}>
        <path d="M36 118 A 84 84 0 0 1 204 118" fill="none" stroke="#3a3428" strokeWidth="10" />
        <path
          d="M36 118 A 84 84 0 0 1 204 118"
          fill="none"
          stroke={color}
          strokeWidth="10"
          strokeDasharray={`${clamped * 264} 264`}
        />
        <line x1={warnTick.x1} y1={warnTick.y1} x2={warnTick.x2} y2={warnTick.y2} stroke="#e2b15a" strokeWidth="2" />
        <line x1={failTick.x1} y1={failTick.y1} x2={failTick.x2} y2={failTick.y2} stroke="#ff6a4a" strokeWidth="2" />
        <line x1="120" y1="118" x2={nx} y2={ny} stroke="#f4efe4" strokeWidth="2" />
        <circle cx="120" cy="118" r="4" fill="#f4efe4" />
        <text x="28" y="142" fill="#e2b15a" fontSize="10" fontFamily="Geist Mono Variable, monospace">
          warn {warn.toFixed(2)}
        </text>
        <text x="156" y="142" fill="#ff6a4a" fontSize="10" fontFamily="Geist Mono Variable, monospace">
          fail {fail.toFixed(2)}
        </text>
      </svg>
      <div className="display -mt-2 text-5xl">{score.toFixed(3)}</div>
      <div className="mono mt-1 text-xs" style={{ color }}>
        {verdict}
      </div>
    </div>
  );
}
