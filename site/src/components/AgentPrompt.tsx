import { useEffect, useRef, useState } from "react";
import { toolPrompts } from "../agents";
import type { Tool } from "../examples";
import { copyText } from "../lib";
import { Arrow, Terminal, ToolIcon } from "./Icons";
import "./agent-prompt.css";

type Props = { tool: Tool; copied: boolean; onCopy: () => void };

// Wrap flags with their arguments. Keep every space and newline for manual copying.
function PromptText({ text }: { text: string }) {
  return text.split(/(^ci-kit .+(?:\nci-kit .+)*$|https:\/\/\S+)/gm).map((part, i) => {
    if (part.startsWith("https://")) return <span key={i}>{part}</span>;
    if (!part.startsWith("ci-kit ")) return part;
    return (
      <code key={i}>
        {part.split(/(\n)/).map((line, j) => {
          if (line === "\n") return line;
          const tokens = line.split(/( +)(?!")/);
          return (
            <span className="prompt-command" key={j}>
              {tokens.map((token, k) => token.trim() ? <span key={k}>{token}</span> : token)}
            </span>
          );
        })}
      </code>
    );
  });
}

export function AgentPrompt({ tool, copied, onCopy }: Props) {
  const prompt = toolPrompts[tool.name];
  const dialog = useRef<HTMLDialogElement>(null);
  const preview = useRef<HTMLDivElement>(null);
  const [manual, setManual] = useState(false);
  const [more, setMore] = useState(false);

  function checkScroll() {
    const el = preview.current;
    if (el) setMore(el.scrollHeight - el.scrollTop > el.clientHeight + 2);
  }

  useEffect(() => {
    const observer = new ResizeObserver(checkScroll);
    if (preview.current) observer.observe(preview.current);
    return () => observer.disconnect();
  }, []);

  function selectPrompt() {
    const el = preview.current;
    if (!el) return;
    el.focus();
    window.getSelection()?.selectAllChildren(el);
  }

  function showPreview(select: boolean) {
    setManual(select);
    if (!dialog.current?.open) dialog.current?.showModal();
    if (preview.current) preview.current.scrollTop = 0;
    checkScroll();
    if (select) selectPrompt();
  }

  async function copyPrompt() {
    try {
      await copyText(prompt);
      onCopy();
    } catch {
      showPreview(true);
    }
  }

  return (
    <>
      <div className="quick-prompt" role="group" aria-label={tool.label + " agent prompt"}>
        <button type="button" className="prompt-copy" onClick={copyPrompt}>
          <Terminal />
          <span aria-hidden={copied}>Copy agent prompt</span>
          {copied && <span className="copy-done">Copied!</span>}
        </button>
        <button
          type="button"
          className="prompt-more"
          aria-haspopup="dialog"
          aria-label={"Preview prompt for " + tool.label}
          title={"Preview prompt for " + tool.label}
          onClick={() => showPreview(false)}
        >
          <svg width="16" height="16" viewBox="0 0 16 16" fill="none" aria-hidden="true">
            <path d="m4 6 4 4 4-4" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round"/>
          </svg>
        </button>
      </div>
      <span className="sr-only" role="status">{copied ? tool.label + " prompt copied." : ""}</span>
      <dialog
        className="agent-prompt"
        ref={dialog}
        aria-labelledby="prompt-title"
        onClose={() => {
          const selection = window.getSelection();
          if (preview.current?.contains(selection?.anchorNode ?? null)) selection?.removeAllRanges();
        }}
        onClick={(event) => {
          if (event.target === dialog.current) dialog.current.close();
        }}
      >
        <div className="prompt-sheet">
          <div className="prompt-header">
            <ToolIcon name={tool.name} />
            <h2 id="prompt-title">{tool.label} prompt</h2>
            <button aria-label="Close prompt" onClick={() => dialog.current?.close()}>×</button>
          </div>
          {manual && <p role="alert">Clipboard blocked. Copy the selected text into your agent.</p>}
          <div className="prompt-body" ref={preview} tabIndex={0} onScroll={checkScroll}>
            <PromptText text={prompt} />
          </div>
          <div className="prompt-actions">
            {more ? <span>More below <Arrow direction="down" /></span> :
              <a href={tool.name === "prove" || tool.name === "license" ? `/docs/${tool.name}#build-from-source` : "/docs/cli#install-locally"}>Install ci-kit <Arrow /></a>}
            <button className="copy-btn" onClick={manual ? selectPrompt : copyPrompt}>
              {manual ? "Select prompt" : copied ? "Copied!" : "Copy prompt"}
            </button>
          </div>
        </div>
      </dialog>
    </>
  );
}
