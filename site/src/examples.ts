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
    description: "The discount changed the price. Compare the screenshots to see what else moved by 36 pixels.",
  },
  {
    name: "lint",
    label: "Lint",
    summary: "Check changed lines against repo rules",
    title: "What slipped into the diff?",
    takeaway: "A debug log and a missing test update.",
    description: "Find the debug log and the missing test update in a checkout change. Fix both and rerun the rules.",
  },
  {
    name: "pr-brief",
    label: "PR Brief",
    summary: "Trace a change to callers and tests",
    title: "Who gets the discount?",
    takeaway: "Everyone. The code never checks membership.",
    description: "Follow one changed line from the checkout total to its callers and tests before approving the PR.",
  },
  {
    name: "prove",
    label: "Prove",
    summary: "Replay a call on two commits",
    title: "What does price(20) return?",
    takeaway: "The same call returns $20 on the base and $18 on the head.",
    description: "Compare checkout totals on two commits and replay a change with ci-kit Prove, available from source.",
  },
  {
    name: "license",
    label: "License",
    summary: "Check dependency licenses",
    title: "Can we ship this font?",
    takeaway: "The new font license rules out commercial use.",
    description: "Compare three versions of a receipt font against a commercial use policy. Trace a blocked dependency to its license text.",
  },
  {
    name: "release",
    label: "Release",
    summary: "Check upgrade instructions",
    title: "What changed for customers?",
    takeaway: "Sessions expire after 7 days instead of 30.",
    description: "Check the evidence behind a change in session length and fill in the missing upgrade instruction.",
  },
] as const;

export type Tool = (typeof examples)[number];

export function examplePath(tool: Tool, caseId: string = cases[0].id) {
  const path = "/examples/" + tool.name;
  return tool.name === "ci-doctor" && caseId !== cases[0].id ? path + "/" + caseId : path;
}

const takeaways = {
  registry: "npm returned 503. Wait for recovery, then retry.",
  test: "Expected 12, got 13. Check the rounding.",
  format: "With approval, ci-kit can open a draft PR.",
  deploy: "Check which version is live before retrying.",
  recurring: "Two retries failed. Check the runner network.",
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
          description: tool.description,
          takeaway: tool.takeaway,
          tool,
          localCommand: tool.name === "release" ? "ci-kit release --report" : firstRun[tool.name],
        },
      ],
);
