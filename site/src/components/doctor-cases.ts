import type { Scenario } from "./DoctorMemory";

// Fictional cases for the browser walkthrough. No logs or credentials leave the page.
export type Case = {
  id: Scenario;
  label: string;
  job: string;
  command: string;
  context: string;
  evidence: string;
  source?: string;
  rule: string;
  history: string;
  cause: string;
  suggestion: string;
  verify: string;
  retry: number;
  fix: number;
  decision: "rerun" | "fix" | "review";
  next: string;
  permission: string;
  outcome: string;
};

export const cases: Case[] = [
  {
    id: "registry",
    label: "Registry outage",
    job: "Install dependencies",
    command: "npm ci",
    context: "npm error code E503",
    evidence: "npm error 503 Service Unavailable - GET https://registry.npmjs.org/ms",
    rule: "npm returned HTTP 503 on the first attempt. Wait for the registry to recover.",
    history: "4 of 5 retries passed",
    cause: "npm returned 503. The same lockfile worked after a previous outage. Wait for npm to recover, then retry.",
    suggestion: "Keep the lockfile. The same dependencies installed on the second attempt in run #391.",
    verify: "npm ci",
    retry: 96,
    fix: 4,
    decision: "rerun",
    next: "Retry failed jobs",
    permission:
      "With approval, CI Doctor can request one retry of failed jobs and their dependents on the same commit. Check that the workflow is safe to repeat.",
    outcome: "Attempt 2 passed on the same commit. The watchdog recorded the successful retry.",
  },
  {
    id: "test",
    label: "Unit test",
    job: "Test invoices",
    command: "go test ./...",
    context: "--- FAIL: TestInvoice (0.02s)",
    evidence: "invoice_test.go:42: got 13, want 12",
    source: '41  total := invoice.Total()\n42  if total != 12 {\n43      t.Errorf("got %d, want 12", total)\n44  }',
    rule: "TestInvoice expected 12 and got 13. Check the calculation and the test fixture.",
    history: "3 matches · 2 later commits passed",
    cause: "TestInvoice expected 12 and got 13. Check whether rounding each item adds an extra unit.",
    suggestion:
      "If the fixture is correct, round the final total once. That fixed a similar failure in PR #103.",
    verify: "go test ./... -run '^TestInvoice$'",
    retry: 3,
    fix: 97,
    decision: "fix",
    next: "Check the invoice total",
    permission:
      "Test the change yourself. CI Doctor can open a draft PR from a prepared branch with --fix-branch and --apply. It never commits the model’s suggestion.",
    outcome: "A later commit passed after the team changed the calculation. Compare the commits to see what changed.",
  },
  {
    id: "format",
    label: "Go format",
    job: "Check formatting",
    command: "golangci-lint run",
    context: "billing/invoice.go:8:1: File is not properly formatted (gofmt)",
    evidence: "billing/tax.go:4:1: File is not properly formatted (gofmt)",
    rule: "Only two Go files failed the formatting check. Both can be fixed with gofmt.",
    history: "3 matches · 1 draft still open",
    cause: "gofmt flagged two files. A retry will fail until you format them.",
    suggestion:
      "Format billing/invoice.go and billing/tax.go. Review the diff, then check that the formatter lists no files.",
    verify: "gofmt -l billing/invoice.go billing/tax.go",
    retry: 2,
    fix: 99,
    decision: "fix",
    next: "Open a draft fix PR",
    permission:
      "With --apply and write access, the built-in Go formatter can prepare a draft for eligible files. Review the diff and verify CI before merging.",
    outcome: "Draft PR #106 is open. This entry stays unresolved until a follow-up run shows what happened.",
  },
  {
    id: "deploy",
    label: "Deployment",
    job: "Deploy API",
    command: "kubectl rollout status deploy/api",
    context: "Waiting for rollout: 2 old replicas pending termination…",
    evidence: "error: timed out waiting for the condition",
    rule: "The rollout timed out. Check which version is live before retrying.",
    history: "2 matches · 1 unresolved",
    cause: "The rollout timed out. Some replicas may already be running the new version.",
    suggestion:
      "Inspect the running version and rollout events. Ask the release owner whether to finish or roll back before retrying.",
    verify: "kubectl rollout history deployment/api",
    retry: 9,
    fix: 36,
    decision: "review",
    next: "Review the deployment",
    permission:
      "The deployment may have changed production. Local safeguards block automatic recovery even when a model favors retrying.",
    outcome:
      "The release owner is checking the live version. A note records the handoff while the outcome remains unresolved.",
  },
  {
    id: "recurring",
    label: "Recurring failure",
    job: "Fetch build image",
    command: "docker pull registry.example.com/ci/build:stable",
    context: "Downloading image layers…",
    evidence: "read: connection reset by peer (ECONNRESET)",
    rule: "Two retries failed and none passed. CI Doctor blocks another automatic retry.",
    history: "Both retries failed",
    cause: "The connection keeps dropping during the same image pull. Check the registry and runner network.",
    suggestion:
      "Compare the runner logs for both attempts. Test registry access from the same network.",
    verify: "curl -I https://registry.example.com/v2/",
    retry: 14,
    fix: 28,
    decision: "review",
    next: "Investigate before retrying",
    permission:
      "With two or more observed failed retries and no passing retry, CI Doctor asks a maintainer to investigate. History can block an action but cannot authorize one.",
    outcome:
      "A maintainer took the investigation. This failure remains open, and the two observed retries are still the only ones counted.",
  },
];
