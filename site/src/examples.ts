import { cases } from "./components/doctor-cases";
import { firstRun } from "./workflows";

export const examples = [
  { name: "ci-doctor", label: "CI Doctor", summary: "Diagnose a failed run" },
  {
    name: "visual-diff",
    label: "Visual Diff",
    summary: "Compare two screenshots",
    title: "What moved at checkout?",
    takeaway: "The total dropped $6. The button shifted 36 px.",
    searchTitle: "Catch visual regressions with a screenshot diff",
    description: "Visual Diff compares two PNGs pixel by pixel. In this checkout, the price drops by $6 and the payment button shifts 36 pixels to the right.",
  },
  {
    name: "lint",
    label: "Lint",
    summary: "Check changed lines against repo rules",
    title: "What slipped into the diff?",
    takeaway: "A debug log and a missing test update.",
    searchTitle: "How to lint changed lines in a pull request",
    description: "ci-kit Lint checks the diff against repository rules. This pull request adds a debug log and changes checkout logic without updating its tests.",
  },
  {
    name: "pr-brief",
    label: "PR Brief",
    summary: "Trace a change to callers and tests",
    title: "Who gets the discount?",
    takeaway: "Everyone. The code never checks membership.",
    searchTitle: "How to trace a pull request to callers and tests",
    description: "PR Brief traces the price change to the cart and its tests. The discount reaches guests because the code never checks membership.",
  },
  {
    name: "prove",
    label: "Prove",
    summary: "Replay a call on two commits",
    title: "What does price(20) return?",
    takeaway: "The same call returns $20 on the base and $18 on the head.",
    searchTitle: "Compare function outputs across Git commits",
    description: "Prove replays the same call on two commits. In this example, price(20) returns $20 on the base commit and $18 on the pull request.",
  },
  {
    name: "test-check",
    label: "Test Check",
    summary: "Run new tests on the old code",
    title: "Do these tests check the discount?",
    takeaway: "Test Check runs new tests on the old code. They should fail there.",
    searchTitle: "Check that a new test fails without the change",
    description: "Test Check runs a pull request’s new tests on the old code. Of the three tests in this sample, one already passed before the discount was added.",
  },
  {
    name: "license",
    label: "License",
    summary: "Check dependency licenses",
    title: "Can we ship this font?",
    takeaway: "The new font license rules out commercial use.",
    searchTitle: "Check a dependency license for commercial use",
    description: "The sample font’s new license rules out commercial use. Compare the terms across three versions to see which one meets the project’s policy.",
  },
  {
    name: "release",
    label: "Release",
    summary: "Check upgrade instructions",
    title: "What changed for customers?",
    takeaway: "Sessions expire after 7 days instead of 30.",
    searchTitle: "Spot missing migration steps in release notes",
    description: "Sessions now expire after 7 days instead of 30. Trace the change to its source and add the missing upgrade instructions before publishing.",
  },
] as const;

export type Tool = (typeof examples)[number];

export function examplePath(tool: Tool, caseId: string = cases[0].id) {
  const path = "/examples/" + tool.name;
  return tool.name === "ci-doctor" && caseId !== cases[0].id ? path + "/" + caseId : path;
}

const takeaways = {
  registry: "npm returned 503. Wait for recovery, then retry.",
  test: "TestInvoice got 13 instead of 12.",
  format: "Run gofmt on the two files before retrying.",
  deploy: "Check which version is live before retrying.",
  recurring: "Two retries failed. Check the runner network.",
};

const caseTitles = {
  registry: "When to retry npm ci after a 503 in GitHub Actions",
  test: "How to debug a failing Go test in GitHub Actions",
  format: "How to fix a gofmt failure in GitHub Actions",
  deploy: "Should you retry a timed-out Kubernetes rollout?",
  recurring: "Debug repeated Docker pull failures in CI",
};

const questions = {
  registry: "Should you retry a failed npm install?",
  test: "Why did the invoice test fail?",
  format: "Can CI fix this Go formatting error?",
  deploy: "Is it safe to retry this deployment?",
  recurring: "What if the retry fails too?",
};

export type Example = {
  path: string;
  title: string;
  searchTitle: string;
  description: string;
  takeaway: string;
  tool: Tool;
  caseId?: string;
  localCommand: string;
};

export const examplePages = examples.flatMap<Example>((tool) =>
  tool.name === "ci-doctor"
    ? cases.map((sample) => ({
        path: examplePath(tool, sample.id),
        searchTitle: caseTitles[sample.id],
        title: questions[sample.id],
        description: sample.cause,
        takeaway: takeaways[sample.id],
        tool,
        caseId: sample.id,
        localCommand: `ci-kit ci-doctor --log - --json <<'LOG'
${sample.context}
${sample.evidence}
LOG`,
      }))
    : [
        {
          path: examplePath(tool),
          title: tool.title,
          searchTitle: tool.searchTitle,
          description: tool.description,
          takeaway: tool.takeaway,
          tool,
          localCommand: tool.name === "release" ? "ci-kit release --report" : firstRun[tool.name],
        },
      ],
);
