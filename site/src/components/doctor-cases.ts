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
    rule: "The npm registry returned HTTP 503. All failures look temporary on this first attempt.",
    history: "4 of 5 previous retries passed",
    cause:
      "The registry accepted the request but couldn’t serve the package. The same lockfile worked after previous outages.",
    suggestion: "Leave the lockfile alone. Once npm recovers, retry the failed jobs on the same commit.",
    verify: "npm ci",
    retry: 96,
    fix: 4,
    decision: "rerun",
    next: "Retry failed jobs",
    permission:
      "With approval, CI Doctor can request one retry of failed jobs and their dependents on the same commit. Check that the workflow is safe to repeat.",
    outcome: "Attempt 2 passed on the same commit. The watchdog observed the result and updated the retry record.",
  },
  {
    id: "test",
    label: "Unit test",
    job: "Test invoices",
    command: "go test ./...",
    context: "--- FAIL: TestInvoice (0.02s)",
    evidence: "invoice_test.go:42: got 13, want 12",
    source: '41  total := invoice.Total()\n42  if total != 12 {\n43      t.Errorf("got %d, want 12", total)\n44  }',
    rule: "TestInvoice expected 12 and got 13 on line 42. A failing assertion needs a code or test change.",
    history: "3 matches · 2 later commits passed",
    cause:
      "The total is one unit too high. A previous maintainer fixed a similar mismatch by rounding once. Check whether the calculation rounds each item first.",
    suggestion:
      "If the fixture is correct, sum the unrounded line amounts and round the final total once. Keep the expected value at 12.",
    verify: "go test ./... -run '^TestInvoice$'",
    retry: 3,
    fix: 97,
    decision: "fix",
    next: "Fix the invoice total",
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
    rule: "Both failures name Go files that need formatting. No other errors appear in this run.",
    history: "3 matches · 1 draft still open",
    cause: "Both diagnostics come from gofmt. The same files will fail again until their formatting changes.",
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
    rule: "The deployment timed out. The log doesn’t establish which version is live. This step requires human review.",
    history: "2 matches · 1 unresolved",
    cause:
      "Some replicas may already be serving the new version. A timeout only tells us that the rollout did not finish in time.",
    suggestion:
      "Inspect the running version and rollout events. Ask the release owner whether to finish or roll back before retrying.",
    verify: "kubectl rollout history deployment/api",
    retry: 9,
    fix: 36,
    decision: "review",
    next: "Request manual review",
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
    rule: "This connection reset looks temporary in isolation. Two related retries failed and none passed, so history blocks another automatic retry.",
    history: "0 of 2 previous retries passed",
    cause:
      "The connection keeps dropping during the same image pull. A persistent network or registry issue could explain the pattern.",
    suggestion:
      "Check registry availability and runner connectivity from the affected network. Compare the failed attempts before spending another retry.",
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
