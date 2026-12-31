// A small, local reference for redacted log excerpts. Never evaluate or echo input.
export const problems = [
  {
    label: "npm E503",
    example: "npm error 503 Service Unavailable",
    pattern: /\b(?:npm (?:err!|error) (?:code )?e?503|e503|503 service unavailable)\b/i,
    title: "A service was unavailable",
    next: "Find the failed request and check that service’s status. If it was a package download, retry the failed job once after recovery, only if its steps are safe to repeat.",
    link: "/examples/ci-doctor", action: "Walk through an npm outage",
  },
  {
    label: "Git history",
    example: "fatal: bad object HEAD^",
    pattern: /(?:fatal: (?:bad (?:revision|object)|not a valid object name|ambiguous argument)|no merge base|shallow (?:clone|repository))/i,
    title: "Check the commit and fetch depth",
    next: "Confirm the requested revision belongs to the repository. Run git rev-parse --is-shallow-repository in the checkout. If history is missing, fetch the required commits before comparing branches.",
    link: "/learn/github-actions-checkout-sha", action: "Compare the PR head and merge commit",
  },
  {
    label: "Test failure",
    example: "AssertionError: expected 12 to equal 13",
    pattern: /\b(?:AssertionError|assertion failed|expected .{1,80} (?:to (?:be|equal)|but (?:was|got)))\b|--- FAIL: /i,
    title: "Reproduce the failing assertion",
    next: "Save the expected and actual values. Run the test alone on the same commit, then in the original order with the same seed. A single passing retry cannot establish the cause.",
    link: "/learn/flaky-tests-and-retries", action: "Test for order dependence",
  },
  {
    label: "Build error",
    example: "main.go:9:2: undefined: formatTotal",
    pattern: /(?:\.go:\d+:\d+: (?:undefined:|cannot use|syntax error)|\berror TS\d{4,5}:|\bcannot find (?:module|symbol)\b)/i,
    title: "Inspect the first compiler error",
    next: "Open the referenced file at the failing commit. Check the spelling, imports and generated files against a clean build with the runner’s toolchain before retrying.",
    link: "#which-line-explains-the-failure-", action: "Replay a build failure",
  },
  {
    label: "Deployment",
    example: "error: timed out waiting for the condition",
    pattern: /timed out waiting for the condition|progress deadline exceeded|exceeded its progress deadline|rollout .{0,80}timed out/i,
    title: "Check the live state before another rollout",
    next: "A timeout can leave work running. Compare the deployed revision with the intended one and inspect status and events before deciding whether another deployment is necessary.",
    link: "/examples/ci-doctor/deploy", action: "Inspect a deployment timeout",
  },
  {
    label: "Disk space",
    example: "ENOSPC: no space left on device",
    pattern: /\bno space left on device\b/i,
    title: "Check the runner’s storage",
    next: "On Linux, compare df -h and df -i on the affected filesystem. Find which build step fills it. Limit generated artifacts or cache size, then confirm the job fits on a fresh runner.",
    link: "/docs/ci-doctor#read-the-diagnosis", action: "Interpret the full job diagnosis",
  },
];

export function lookup(input: string) {
  const text = input.trim();
  if (!text) return [];
  const matches = problems.filter(p => p.pattern.test(text));
  if (matches.length) return matches;
  const terms = text.toLowerCase().split(/\s+/);
  return problems.filter(p => {
    const keywords = [p.label, p.title, p.example].join(" ").toLowerCase();
    return terms.every(word => keywords.includes(word));
  });
}
