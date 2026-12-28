import { useEffect, useRef, useState } from "react";
import { CopyButton } from "./CopyButton";

export function Workflow({ code }: { code: string }) {
  return code.split(/([\w-]+:|@v\d+\.\d+\.\d+)/g).map((token, index) => {
    if (token.endsWith(":"))
      return (
        <span key={index} className="yaml-key">
          {token}
        </span>
      );
    if (token.startsWith("@"))
      return (
        <span key={index} className="revision">
          {token}
        </span>
      );
    return token;
  });
}

function Script({ code }: { code: string }) {
  return code.split(/('[^'\n]*'|\/\/.*)/g).map((token, index) =>
    index % 2 ? <span key={index} className={token.startsWith("'") ? "yaml-key" : "revision"}>{token}</span> : token);
}

export function CodeBlock({ code, title }: { code: string; title: string }) {
  const pre = useRef<HTMLPreElement>(null);
  const [overflows, setOverflows] = useState(false);

  const [long, setLong] = useState(false);

  useEffect(() => {
    const block = pre.current!;
    const measure = () => {
      setOverflows(block.scrollWidth > block.clientWidth);
      setLong(block.scrollHeight > block.clientHeight + 1);
    };
    const observer = new ResizeObserver(measure);
    observer.observe(block);
    document.fonts.ready.then(measure);
    return () => observer.disconnect();
  }, [code]);

  return (
    <div className={title === "Workflow step" ? "snippet job-step" : "snippet"}>
      <div className="snippet-title mono">{title}</div>
      <pre ref={pre} tabIndex={0} className={overflows ? "overflows" : undefined}>
        <code>{title.endsWith(".yml") || title.startsWith("Workflow") ? <Workflow code={code} /> : title.endsWith(".ts") ? <Script code={code} /> : code}</code>
      </pre>
      {(overflows || long) && (
        <div className="scroll-hint">{long ? "↕ Scroll for more lines" : "↔ Scroll for full lines"}</div>
      )}
      <CopyButton key={code} value={code} />
    </div>
  );
}
