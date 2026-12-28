import { useEffect, useState, type ReactNode } from "react";
import { copyText } from "../lib";

export function CopyButton({ value, label = "Copy", icon, onCopy }: {
  value: string;
  label?: string;
  icon?: (copied: boolean) => ReactNode;
  onCopy?: () => void;
}) {
  const [status, setStatus] = useState("Copy");

  useEffect(() => {
    if (status === "Copy") return;
    const id = window.setTimeout(() => setStatus("Copy"), 2000);
    return () => window.clearTimeout(id);
  }, [status]);

  async function copy() {
    try {
      await copyText(value);
      setStatus("Copied");
      onCopy?.();
    } catch {
      setStatus("Copy failed");
    }
  }

  const text = status === "Copy" ? label : status;
  return (
    <button type="button" className="copy-btn" aria-label={text} onClick={copy}>
      {icon ? icon(status === "Copied") : (
        <svg aria-hidden="true" width="16" height="16" viewBox="0 0 16 16" fill="none" stroke="currentColor" strokeWidth="1.4">
          {status === "Copied" ? <path d="m2 8 4 4 8-8" /> : (
            <>
              <rect x="5.5" y="5.5" width="9" height="9" rx="2" />
              <path d="M3.5 10.5a2 2 0 0 1-2-2v-5a2 2 0 0 1 2-2h5a2 2 0 0 1 2 2" />
            </>
          )}
        </svg>
      )}
      <span role="status">{text}</span>
    </button>
  );
}
