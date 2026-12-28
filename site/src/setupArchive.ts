import { strToU8, zipSync } from "fflate";

export const workflowPath = ".github/workflows/ci-kit.yml";

export const licensePath = ".github/workflows/license.yml";
export const testCheckPath = ".github/workflows/test-check.yml";
export const provePath = ".github/workflows/prove.yml";

export type WorkflowPath = typeof workflowPath | typeof provePath | typeof licensePath | typeof testCheckPath;

export function archiveUrl(workflow: string, policy?: string, path: WorkflowPath = workflowPath) {
  const files: Record<string, Uint8Array> = { [path]: strToU8(workflow) };
  if (policy) files[".ci-kit.yml"] = strToU8(policy);
  // A fixed local time keeps the prerendered and hydrated ZIP bytes identical.
  const bytes = zipSync(files, { level: 0, mtime: new Date(2026, 0, 1) });
  return "data:application/zip;base64," + btoa(String.fromCharCode(...bytes));
}
