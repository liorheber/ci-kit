import { useEffect, useState } from "react";
import { copyText } from "../lib";

export function CopyButton({ value }: { value: string }) {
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
    } catch {
      setStatus("Copy failed");
    }
  }

  return (
    <button type="button" className="copy-btn" onClick={copy} aria-live="polite">
      <svg aria-hidden="true" width="16" height="16" viewBox="0 0 16 16" fill="none" stroke="currentColor" strokeWidth="1.4">
        {status === "Copied" ? <path d="m2 8 4 4 8-8" /> : (
          <>
            <rect x="5.5" y="5.5" width="9" height="9" rx="2" />
            <path d="M3.5 10.5a2 2 0 0 1-2-2v-5a2 2 0 0 1 2-2h5a2 2 0 0 1 2 2" />
          </>
        )}
      </svg>
      {status}
    </button>
  );
}
