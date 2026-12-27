import { strToU8, zipSync } from "fflate";

export const workflowPath = ".github/workflows/ci-kit.yml";

export function archiveUrl(workflow: string, policy?: string) {
  const files: Record<string, Uint8Array> = { [workflowPath]: strToU8(workflow) };
  if (policy) files[".ci-kit.yml"] = strToU8(policy);
  // A fixed local time keeps the prerendered and hydrated ZIP bytes identical.
  const bytes = zipSync(files, { level: 0, mtime: new Date(2026, 0, 1) });
  return "data:application/zip;base64," + btoa(String.fromCharCode(...bytes));
}
