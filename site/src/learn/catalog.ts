import { comparisons } from "./comparisons";
import { essay } from "./essay";
import { study } from "./study";
import { tutorials } from "./tutorials";
import type { Article } from "./types";

const failure: Article = {
  slug: "prove-ci-failure",
  title: "Why CI failed with zero reported behavior changes",
  summary: "Prove reported zero changed results, yet its test failed. Two inputs could not be compared reliably. A change to the Python input generator fixed the next CI run.",
  tool: "prove",
  sections: [
    {
      title: "What the runner saw",
      blocks: [
        "On December 27, 2026, [run 52122991097](https://github.com/liorheber/ci-kit/actions/runs/52122991097) failed during `go test -race ./...` on the Prove pull request. The Windows job passed. The failing assertion was in [TestProveRecordShapes](https://github.com/liorheber/ci-kit/blob/11e6674f61069aab66937384fa92633b80c00599/internal/cli/prove_rows_test.go#L11-L37).",
        { title: "Excerpt from the verify job", code: "prove_rows_test.go:25: prove [--base HEAD^ --trust]: exit 2, want 0" },
        "The command printed a partial JSON report to stdout. Checking only stderr would have missed the explanation.",
        { headers: ["Inputs", "What Prove recorded"], rows: [
          ["12 compared", "Both versions returned comparable results. No differences appeared in these calls."],
          ["5 base_rejected", "The original function rejected the input."],
          ["2 asymmetric_unsupported", "Prove could not compare both sides reliably. The report stayed partial."],
        ] },
      ],
    },
    {
      title: "How one missing value changed the comparison",
      blocks: [
        "The original Python loop unpacked each row into a label and count before calling `repeat(label, count)`. The proposed code used `starmap(repeat, records)`. With just a label, unpacking fails, while Python’s [repeat function](https://docs.python.org/3/library/itertools.html#itertools.repeat) produces an unbounded iterator when the count is omitted.",
        "The generator had inferred a two-column record and then tried shorter rows as well. The [fix in c716f78](https://github.com/liorheber/ci-kit/commit/c716f78f07f446ce90f45c36f7fbe43e0fcd48a5) keeps those probes for code that explicitly checks record lengths. A reviewer can still supply a short row. The test requires that case to remain unresolved.",
      ],
    },
    {
      title: "How to verify the outcome",
      blocks: [
        "The [next run on c716f78](https://github.com/liorheber/ci-kit/actions/runs/52123124311) passed the same race test step after the code changed. A retry of the original commit would tell us something different. This investigation uses the run logs and Git history. The patch changed Prove’s input generator.",
        "In a clone of the [ci-kit repository](https://github.com/liorheber/ci-kit), inspect the changes without executing either revision. The fetch contacts GitHub to retrieve the original PR history, which a main-only clone may lack. Use a full clone for this comparison.",
        { title: "Inspect the two commits", code: "git fetch origin refs/pull/56/head\ngit diff 11e6674 c716f78 -- internal/prove/python.py\ngit show 11e6674:internal/cli/prove_rows_test.go" },
        "When [Prove](/docs/prove) exits 2, read the status and skipped inputs before interpreting a zero change count. For a different failure, start with the [GitHub Actions diagnosis guide](/learn/diagnose-github-actions).",
      ],
    },
  ],
};

const compatibility: Article = {
  slug: "compatibility",
  title: "Which ci-kit checks can run offline?",
  summary: "All eight tools have a local mode without a model key. What you need on disk depends on the check. A saved log is enough for CI Doctor, while Prove needs an isolated environment to execute code.",
  tool: "configuration",
  sections: [
    {
      title: "What to have ready",
      blocks: [
        "Use the [v0.5.0 binaries](/docs/cli#install-locally) on Linux, macOS or Windows, on x64 or Arm64. Install the tools and fetch any inputs before disconnecting. The table describes local checks.",
        { headers: ["Tool", "Local inputs", "What still needs attention"], rows: [
          ["[CI Doctor](/docs/ci-doctor#try-it-offline)", "A saved failed step via `--log`", "Live run lookup and recovery need GitHub access."],
          ["[Visual Diff](/docs/visual-diff)", "Two PNGs or local Storybook builds and Chrome", "Builds may load remote fonts or images. PNG comparison needs no browser."],
          ["[Lint](/docs/lint)", "Two commits and a policy or presets", "Use `--offline` and check the rule count. Posting a comment uses the network."],
          ["[PR Brief](/docs/pr-brief)", "Both revisions in a local Git clone", "Direct references may miss indirect callers. No tests run."],
          ["[Prove](/docs/prove)", "Two revisions and the runtime for the code", "Start with a dry run. Actual replay executes repository code, which can access the network unless isolated."],
          ["[Test Check](/docs/test-check)", "Two commits, the test runner and installed packages", "Needs v0.6.0 or later. It runs project code, which can reach the network."],
          ["[License](/docs/license)", "Go modules or npm package-lock.json v2 or v3, plus local license evidence", "Cached, installed or vendored packages can supply missing terms. Review gaps manually."],
          ["[Release](/docs/release)", "Commit history and release tags", "Labels and draft creation need GitHub. Preview locally first."],
        ] },
      ],
    },
    {
      title: "Which runtimes can Prove use?",
      blocks: [
        "Match the project’s runtime and prepare dependencies before replaying a call. [Prove’s runtime reference](https://github.com/liorheber/ci-kit/blob/v0.5.0/docs/prove.md#runtime-coverage) describes supported inputs and gaps.",
        { headers: ["Runtime", "Example and limits"], rows: [
          ["Python 3.9+", "Functions and finite generators. Decorators and complex objects can limit replay."],
          ["JavaScript and TypeScript", "CommonJS and ES modules. Use Node 24 for erasable TypeScript. JSX and bundler aliases can require another approach."],
          ["Go 1.22.2+", "Same-package calls and methods. Vendor modules or prepare an offline cache."],
          ["JDK 17+", "A subset of Java methods. Both javac and java must be available. Overloads and external jars can block replay."],
        ] },
      ],
    },
    {
      title: "What runs in GitHub Actions?",
      blocks: [
        "The [starter workflow](/docs#add-the-workflow) runs PR Brief and Lint, previews releases and calls CI Doctor on failure. GitHub hosts the workflow and provides repository access. The default settings keep model calls off.",
        "Add [Visual Diff](/#start/visual-diff), [License](/#start/license) or [Prove](/#start/prove) separately. Keep execution of untrusted code isolated from privileged jobs. Review the [agent prompts](/docs/agents) before sharing any output.",
      ],
    },
  ],
};

export const groups = [
  { id: "guides", label: "Guides", articles: tutorials },
  { id: "comparisons", label: "Comparisons", articles: comparisons },
  { id: "research", label: "Field reports", articles: [study, failure] },
  { id: "essays", label: "Essays", articles: [essay] },
  { id: "reference", label: "Compatibility", articles: [compatibility] },
];
export const articles = groups.flatMap(group => group.articles);
export const learnPath = (article: Article) => "/learn/" + article.slug;
export const learnSummary = "Diagnose failed GitHub Actions runs, review pull requests and compare CI tools with hands-on guides, reproducible benchmarks and real failure reports.";

// Search visible text, excluding object keys and Markdown link destinations.
function visibleText(value: unknown): string {
  if (typeof value === "string") return value.replace(/\[([^\]]+)\]\([^)]+\)/g, "$1").replace(/`|\*\*/g, "");
  if (value && typeof value === "object") return Object.values(value).map(visibleText).join(" ");
  return "";
}

const searchIndex = groups.flatMap(group => group.articles.map(item => {
  const body = visibleText([group.label, item.summary, item.essay?.intro, item.sections]).replace(/\s+/g, " ");
  return { item, body, text: (item.title + " " + body).toLowerCase() };
}));

export function findArticles(matches: (text: string) => boolean) {
  return searchIndex.filter(entry => matches(entry.text)).map(entry => entry.item)
    .sort((a, b) => Number(matches(b.title.toLowerCase())) - Number(matches(a.title.toLowerCase())));
}

export function matchExcerpt(article: Article, query: string) {
  const body = searchIndex.find(entry => entry.item === article)!.body;
  const words = query.toLowerCase().split(/[\s?.,!]+/).filter(Boolean);
  const term = words.find(word => !article.title.toLowerCase().includes(word));
  if (!term) return article.summary;
  const index = body.toLowerCase().indexOf(term);
  const start = index > 54 ? body.lastIndexOf(" ", index - 40) + 1 : 0;
  const end = body.indexOf(" ", Math.max(start + 128, index + term.length));
  return (start ? "…" : "") + body.slice(start, end < 0 ? undefined : end) + (end < 0 ? "" : "…");
}
