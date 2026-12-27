import { useEffect, useState } from "react";
import { copyText } from "../lib";

export function ShareExample({ path, title }: { path: string; title: string }) {
  const [status, setStatus] = useState("");
  useEffect(() => {
    if (!status) return;
    const timer = window.setTimeout(() => setStatus(""), 2400);
    return () => window.clearTimeout(timer);
  }, [status]);

  async function share() {
    const url = new URL(path, location.origin).href;
    if (navigator.share) {
      try {
        await navigator.share({ title, url });
        return;
      } catch (error) {
        if (error instanceof Error && error.name === "AbortError") return;
      }
    }
    try {
      await copyText(url);
      setStatus("Link copied");
    } catch {
      window.prompt("Copy this example link", url);
    }
  }

  return (
    <button type="button" className="share-example" onClick={share} aria-live="polite">
      <svg
        aria-hidden="true"
        width="18"
        height="18"
        viewBox="0 0 20 20"
        fill="none"
        stroke="currentColor"
        strokeWidth="1.7"
        strokeLinecap="round"
        strokeLinejoin="round"
      >
        <path d="M10 12V2m-4 4 4-4 4 4M5 9H3v9h14V9h-2" />
      </svg>
      {status || "Share"}
    </button>
  );
}
