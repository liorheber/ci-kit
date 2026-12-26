import { CopyButton } from "./CopyButton";

export function CodeBlock({
  code,
  title,
}: {
  code: string;
  title?: string;
}) {
  return (
    <div className="panel overflow-hidden rounded-xl">
      <div className="flex items-center justify-between gap-3 border-b border-line px-3 py-2">
        <span className="mono truncate text-[11px] text-mute">{title ?? "snippet"}</span>
        <CopyButton value={code} />
      </div>
      <pre className="mono overflow-x-auto p-4 text-[12.5px] leading-6 text-paper">
        <code>{code}</code>
      </pre>
    </div>
  );
}
