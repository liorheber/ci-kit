import { useEffect, useRef, useState } from "react";

type Mode = "before" | "after" | "diff" | "slider";

function drawScene(
  ctx: CanvasRenderingContext2D,
  width: number,
  height: number,
  variant: "before" | "after",
) {
  ctx.clearRect(0, 0, width, height);
  ctx.fillStyle = "#10141a";
  ctx.fillRect(0, 0, width, height);

  ctx.fillStyle = "#171c24";
  roundRect(ctx, 18, 18, width - 36, height - 36, 12);
  ctx.fill();
  ctx.strokeStyle = "#2c3544";
  ctx.lineWidth = 1;
  ctx.stroke();

  ctx.fillStyle = "#9aa194";
  ctx.font = "500 12px Geist Variable, sans-serif";
  ctx.fillText("Workspace settings", 36, 48);

  ctx.fillStyle = "#eceee8";
  ctx.font = "600 22px Geist Variable, sans-serif";
  ctx.fillText("Save button", 36, 82);

  ctx.fillStyle = "#9aa194";
  ctx.font = "400 13px Geist Variable, sans-serif";
  wrapText(
    ctx,
    "Primary action used on billing, invites, and profile forms.",
    36,
    108,
    width - 80,
    18,
  );

  const loading = variant === "after";
  const btnW = loading ? 168 : 148;
  const btnH = 40;
  const btnX = 36;
  const btnY = 168;
  ctx.fillStyle = loading ? "#c9842a" : "#2f6fed";
  roundRect(ctx, btnX, btnY, btnW, btnH, 8);
  ctx.fill();

  ctx.fillStyle = "#f7f4ee";
  ctx.font = "600 14px Geist Variable, sans-serif";
  if (loading) {
    ctx.beginPath();
    ctx.arc(btnX + 22, btnY + btnH / 2, 7, 0, Math.PI * 1.6);
    ctx.strokeStyle = "#f7f4ee";
    ctx.lineWidth = 2;
    ctx.stroke();
    ctx.fillText("Saving", btnX + 40, btnY + 25);
  } else {
    ctx.fillText("Save changes", btnX + 28, btnY + 25);
  }

  ctx.fillStyle = "#9aa194";
  ctx.font = "400 12px Geist Mono Variable, monospace";
  ctx.fillText("button--primary", 36, height - 36);
}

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

function wrapText(
  ctx: CanvasRenderingContext2D,
  text: string,
  x: number,
  y: number,
  maxWidth: number,
  lineHeight: number,
) {
  const words = text.split(" ");
  let line = "";
  let yy = y;
  for (const word of words) {
    const test = line ? `${line} ${word}` : word;
    if (ctx.measureText(test).width > maxWidth) {
      ctx.fillText(line, x, yy);
      line = word;
      yy += lineHeight;
    } else {
      line = test;
    }
  }
  ctx.fillText(line, x, yy);
}

function pixelDiff(a: ImageData, b: ImageData) {
  const out = new ImageData(a.width, a.height);
  let changed = 0;
  for (let i = 0; i < a.data.length; i += 4) {
    const dr = Math.abs(a.data[i] - b.data[i]);
    const dg = Math.abs(a.data[i + 1] - b.data[i + 1]);
    const db = Math.abs(a.data[i + 2] - b.data[i + 2]);
    if (dr + dg + db > 18) {
      out.data[i] = 255;
      out.data[i + 1] = 61;
      out.data[i + 2] = 138;
      out.data[i + 3] = 255;
      changed += 1;
    } else {
      out.data[i] = Math.round(b.data[i] * 0.28);
      out.data[i + 1] = Math.round(b.data[i + 1] * 0.28);
      out.data[i + 2] = Math.round(b.data[i + 2] * 0.28);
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
  const [mode, setMode] = useState<Mode>("slider");
  const [split, setSplit] = useState(22);
  const [stats, setStats] = useState({ changed: 0, ratio: 0 });
  const [ready, setReady] = useState(0);

  useEffect(() => {
    let cancelled = false;
    document.fonts.ready.then(() => {
      if (!cancelled) setReady((n) => n + 1);
    });
    return () => {
      cancelled = true;
    };
  }, []);

  useEffect(() => {
    const canvas = canvasRef.current;
    if (!canvas) return;
    const width = 520;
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
    const next = {
      changed: diff.changed,
      ratio: diff.changed / diff.total,
    };
    setStats(next);
    onStats?.(next);
    paintCanvas(canvas, mode, split);
  }, [ready, onStats, mode, split]);

  useEffect(() => {
    const canvas = canvasRef.current;
    if (!canvas) return;
    paintCanvas(canvas, mode, split);
  }, [mode, split, stats.changed, ready]);

  function paintCanvas(
    canvas: HTMLCanvasElement,
    nextMode: Mode,
    nextSplit: number,
  ) {
    const ctx = canvas.getContext("2d");
    const before = beforeRef.current;
    const after = afterRef.current;
    const diff = diffRef.current;
    if (!ctx || !before || !after || !diff) return;

    if (nextMode === "before") {
      ctx.putImageData(before, 0, 0);
      return;
    }
    if (nextMode === "after") {
      ctx.putImageData(after, 0, 0);
      return;
    }
    if (nextMode === "diff") {
      ctx.putImageData(diff, 0, 0);
      return;
    }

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
    ctx.fillStyle = "#d7f25a";
    ctx.fillRect(cut, 0, 2, canvas.height);
  }

  return (
    <div>
      <div className="mb-3 flex flex-wrap items-center gap-2">
        {(
          [
            ["slider", "Slider"],
            ["before", "Before"],
            ["after", "After"],
            ["diff", "Pixel diff"],
          ] as const
        ).map(([id, label]) => (
          <button
            key={id}
            type="button"
            onClick={() => setMode(id)}
            className={`rounded-md px-2.5 py-1 text-xs ${
              mode === id ? "tab-active" : "hairline text-mute"
            }`}
          >
            {label}
          </button>
        ))}
        <span className="mono ml-auto text-[11px] text-mute">
          {stats.changed.toLocaleString()} px, {(stats.ratio * 100).toFixed(3)}%
        </span>
      </div>
      <div className="overflow-hidden rounded-xl border border-line bg-ink">
        <canvas
          ref={canvasRef}
          className="block h-auto w-full"
          aria-label="Button story before, after, and pixel diff"
        />
      </div>
      {mode === "slider" ? (
        <label className="mt-3 flex items-center gap-3 text-xs text-mute">
          Before
          <input
            type="range"
            min={0}
            max={100}
            value={split}
            onChange={(e) => setSplit(Number(e.target.value))}
            className="w-full"
          />
          After
        </label>
      ) : null}
    </div>
  );
}
