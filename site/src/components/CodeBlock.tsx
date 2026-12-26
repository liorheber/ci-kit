import { CopyButton } from "./CopyButton";

export function CodeBlock({ code, title }: { code: string; title?: string }) {
  return (
    <div className="panel overflow-hidden rounded-sm">
      <div className="flex items-center justify-between gap-3 border-b border-line px-3 py-2">
        <span className="mono truncate text-[11px] text-mute">{title ?? "snippet"}</span>
        <CopyButton value={code} />
      </div>
      <pre className="code-scroll mono overflow-x-auto p-4 text-[12.5px] leading-6 text-paper">
        <code>{code}</code>
      </pre>
      <div className="mono border-t border-line px-3 py-1.5 text-[10px] text-mute sm:hidden">Swipe sideways for the full snippet</div>
    </div>
  );
}
