import { useEffect, useRef, useState } from "react";

type Mode = "before" | "after" | "diff" | "curtain";

function roundRect(
  ctx: CanvasRenderingContext2D,
  x: number,
  y: number,
  w: number,
  h: number,
  r: number,
) {
  ctx.beginPath();
  ctx.moveTo(x + r, y);
  ctx.arcTo(x + w, y, x + w, y + h, r);
  ctx.arcTo(x + w, y + h, x, y + h, r);
  ctx.arcTo(x, y + h, x, y, r);
  ctx.arcTo(x, y, x + w, y, r);
  ctx.closePath();
}

function drawScene(
  ctx: CanvasRenderingContext2D,
  width: number,
  height: number,
  variant: "before" | "after",
) {
  ctx.clearRect(0, 0, width, height);
  ctx.fillStyle = "#efe8d8";
  ctx.fillRect(0, 0, width, height);

  ctx.fillStyle = "#f7f2e8";
  roundRect(ctx, 16, 16, width - 32, height - 32, 10);
  ctx.fill();
  ctx.strokeStyle = "#d9d0be";
  ctx.stroke();

  ctx.fillStyle = "#8a8172";
  ctx.font = "500 11px Geist Mono Variable, monospace";
  ctx.fillText("ACME  /  BILLING", 34, 44);

  ctx.fillStyle = "#1a1814";
  ctx.font = "650 26px Bricolage Grotesque Variable, sans-serif";
  ctx.fillText("Invite a teammate", 34, 78);

  ctx.fillStyle = "#6f675c";
  ctx.font = "400 13px Bricolage Grotesque Variable, sans-serif";
  ctx.fillText("They get access to this workspace after they accept.", 34, 102);

  ctx.fillStyle = "#fffdf8";
  roundRect(ctx, 34, 122, width - 68, 40, 6);
  ctx.fill();
  ctx.strokeStyle = "#d2c8b4";
  ctx.stroke();
  ctx.fillStyle = "#8a8172";
  ctx.font = "400 13px Bricolage Grotesque Variable, sans-serif";
  ctx.fillText("alex@acme.test", 48, 147);

  const loading = variant === "after";
  const btnW = loading ? 156 : 132;
  ctx.fillStyle = loading ? "#9a3412" : "#1a1814";
  roundRect(ctx, 34, 180, btnW, 40, 6);
  ctx.fill();
  ctx.fillStyle = "#fffaf2";
  ctx.font = "600 14px Bricolage Grotesque Variable, sans-serif";
  if (loading) {
    ctx.beginPath();
    ctx.arc(54, 200, 7, 0, Math.PI * 1.55);
    ctx.strokeStyle = "#fffaf2";
    ctx.lineWidth = 2;
    ctx.stroke();
    ctx.fillText("Sending", 70, 205);
  } else {
    ctx.fillText("Send invite", 54, 205);
  }

  ctx.fillStyle = "#8a8172";
  ctx.font = "400 11px Geist Mono Variable, monospace";
  ctx.fillText(loading ? "button--loading" : "button--primary", 34, height - 32);
}

function pixelDiff(a: ImageData, b: ImageData) {
  const out = new ImageData(a.width, a.height);
  let changed = 0;
  for (let i = 0; i < a.data.length; i += 4) {
    const delta =
      Math.abs(a.data[i] - b.data[i]) +
      Math.abs(a.data[i + 1] - b.data[i + 1]) +
      Math.abs(a.data[i + 2] - b.data[i + 2]);
    if (delta > 18) {
      const heat = Math.min(255, 90 + delta);
      out.data[i] = heat;
      out.data[i + 1] = Math.round(heat * 0.38);
      out.data[i + 2] = 28;
      out.data[i + 3] = 255;
      changed += 1;
    } else {
      out.data[i] = Math.round(b.data[i] * 0.55);
      out.data[i + 1] = Math.round(b.data[i + 1] * 0.52);
      out.data[i + 2] = Math.round(b.data[i + 2] * 0.48);
      out.data[i + 3] = 255;
    }
  }
  return { image: out, changed, total: a.width * a.height };
}

export function ButtonCanvas({
  onStats,
}: {
  onStats?: (stats: { changed: number; ratio: number }) => void;
}) {
  const canvasRef = useRef<HTMLCanvasElement>(null);
  const beforeRef = useRef<ImageData | null>(null);
  const afterRef = useRef<ImageData | null>(null);
  const diffRef = useRef<ImageData | null>(null);
  const [mode, setMode] = useState<Mode>("curtain");
  const [split, setSplit] = useState(34);
  const [stats, setStats] = useState({ changed: 0, ratio: 0 });
  const [ready, setReady] = useState(0);
  const drag = useRef(false);

  useEffect(() => {
    let cancelled = false;
    document.fonts.ready.then(() => {
      if (!cancelled) setReady((n) => n + 1);
    });
    return () => {
      cancelled = true;
    };
  }, []);

  function paint(canvas: HTMLCanvasElement, nextMode: Mode, nextSplit: number) {
    const ctx = canvas.getContext("2d");
    const before = beforeRef.current;
    const after = afterRef.current;
    const diff = diffRef.current;
    if (!ctx || !before || !after || !diff) return;
    if (nextMode === "before") return ctx.putImageData(before, 0, 0);
    if (nextMode === "after") return ctx.putImageData(after, 0, 0);
    if (nextMode === "diff") return ctx.putImageData(diff, 0, 0);

    ctx.putImageData(before, 0, 0);
    const cut = Math.round((nextSplit / 100) * canvas.width);
    const slice = ctx.createImageData(canvas.width - cut, canvas.height);
    for (let y = 0; y < canvas.height; y += 1) {
      for (let x = cut; x < canvas.width; x += 1) {
        const si = (y * (canvas.width - cut) + (x - cut)) * 4;
        const di = (y * canvas.width + x) * 4;
        slice.data[si] = after.data[di];
        slice.data[si + 1] = after.data[di + 1];
        slice.data[si + 2] = after.data[di + 2];
        slice.data[si + 3] = after.data[di + 3];
      }
    }
    ctx.putImageData(slice, cut, 0);
    ctx.fillStyle = "#ff5a1f";
    ctx.fillRect(cut - 1, 0, 2, canvas.height);
  }

  useEffect(() => {
    const canvas = canvasRef.current;
    if (!canvas) return;
    const width = 560;
    const height = 280;
    canvas.width = width;
    canvas.height = height;
    const ctx = canvas.getContext("2d", { willReadFrequently: true });
    if (!ctx) return;
    drawScene(ctx, width, height, "before");
    beforeRef.current = ctx.getImageData(0, 0, width, height);
    drawScene(ctx, width, height, "after");
    afterRef.current = ctx.getImageData(0, 0, width, height);
    const diff = pixelDiff(beforeRef.current, afterRef.current);
    diffRef.current = diff.image;
    const next = { changed: diff.changed, ratio: diff.changed / diff.total };
    setStats(next);
    onStats?.(next);
    paint(canvas, mode, split);
  }, [ready, onStats, mode, split]);

  function setFromPointer(clientX: number) {
    const canvas = canvasRef.current;
    if (!canvas) return;
    const rect = canvas.getBoundingClientRect();
    const pct = ((clientX - rect.left) / rect.width) * 100;
    setSplit(Math.max(2, Math.min(98, pct)));
    setMode("curtain");
  }

  return (
    <div>
      <div className="mb-3 flex flex-wrap items-center gap-2">
        {(
          [
            ["curtain", "Curtain"],
            ["before", "Before"],
            ["after", "After"],
            ["diff", "Heatmap"],
          ] as const
        ).map(([id, label]) => (
          <button
            key={id}
            type="button"
            onClick={() => setMode(id)}
            className={`rounded-sm px-2.5 py-1 text-xs ${mode === id ? "tab-active" : "hairline text-mute"}`}
          >
            {label}
          </button>
        ))}
        <span className="mono ml-auto text-[11px] text-mute">
          {stats.changed.toLocaleString()} px, {(stats.ratio * 100).toFixed(3)}%
        </span>
      </div>
      <div className="overflow-hidden rounded-sm border border-line bg-[#efe8d8]">
        <canvas
          ref={canvasRef}
          className="block h-auto w-full cursor-ew-resize touch-none"
          aria-label="Invite form before, after, and pixel heatmap"
          onPointerDown={(e) => {
            drag.current = true;
            e.currentTarget.setPointerCapture(e.pointerId);
            setFromPointer(e.clientX);
          }}
          onPointerMove={(e) => {
            if (drag.current) setFromPointer(e.clientX);
          }}
          onPointerUp={() => {
            drag.current = false;
          }}
        />
      </div>
      <p className="mt-2 text-xs text-mute">Drag the curtain across the invite form.</p>
    </div>
  );
}
