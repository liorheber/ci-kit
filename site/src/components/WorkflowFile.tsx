import { useMemo, useState } from "react";
import { archiveUrl, licensePath, provePath, workflowPath } from "../setupArchive";
import { Workflow } from "./CodeBlock";
import { CopyButton } from "./CopyButton";
import { Arrow } from "./Icons";

export function WorkflowFile({ yaml, rule, ai, path = workflowPath }: {
  yaml: string;
  rule?: string;
  ai: boolean;
  path?: typeof workflowPath | typeof provePath | typeof licensePath;
}) {
  const [saved, setSaved] = useState<string>();
  const url = useMemo(() => archiveUrl(yaml, rule, path), [yaml, rule, path]);
  return (
    <div className="workflow-file">
      <code>{path}</code>
      <div className="workflow-buttons">
        <CopyButton value={yaml} label="Copy workflow" key={yaml} onCopy={() => setSaved(url)} />
        <a href={url} download={path === workflowPath ? "ci-kit-setup.zip" : `ci-kit-${path === provePath ? "prove" : "license"}.zip`} onClick={() => setSaved(url)}>
          <Arrow direction="down" />
          Download ZIP
        </a>
      </div>
      <div role="status" className="workflow-notice">
        {saved && saved !== url && "Workflow changed. Copy or download the updated file."}
      </div>
      <details>
        <summary>
          View YAML <span>{ai ? "AI on trusted PRs" : "No model calls"}</span>
        </summary>
        <pre tabIndex={0} aria-label="Workflow YAML">
          <code>
            <Workflow code={yaml} />
          </code>
        </pre>
      </details>
    </div>
  );
}
