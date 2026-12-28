import { SITE } from "../data";
import type { Block } from "../docs";
import type { Article } from "./types";

export const essay: Article = {
  slug: "ci-tools-i-stopped-paying-for",
  title: "The CI tools I stopped paying for, and the ones I’d still buy",
  searchTitle: "The CI tools I stopped paying for",
  tool: "visual-diff",
  summary: "GenAI has made small, stateless tools so easy to build that I’ve stopped paying for some of them.",
  essay: {
    author: "Lior Heber",
    cover: "/learn/stateless-tools.webp",
    coverAlt: "Kit the fox at a small workbench, across the river from a busy harbour town.",
    share: "/share/stateless-tools.jpg",
    intro: [
      "I still prefer to buy most software. AI can help you write a first version of almost anything, but someone still has to run it. If a tool needs ongoing maintenance, deep domain knowledge, stateful infrastructure or real uptime guarantees, building it in-house is usually a mistake.",
      "Stateless developer tools are the exception. They take an input, return a result and forget about it, so there’s very little to run. Many of them mostly wrap things your team already has in CI. I used to pay providers for some of that work. Now it runs as steps in my own workflow, from an open-source binary called [ci-kit](/).",
    ],
  },
  sections: [
    {
      title: "It started with screenshots",
      blocks: [
        "In December I wanted visual regression testing for UI components, scoped to the pull request. I didn’t want another hosted dashboard and seat license to get it.",
        "Most of the job was already covered. CI can build Storybook. Git knows which files changed. Chrome takes the screenshots, and comparing two PNGs is arithmetic. The missing piece was working out which stories a changed file affects.",
        "So I built a small tool, with help from coding agents, that reads the diff, follows the imports to the affected stories, compares each one before and after, and reports the result on the pull request.",
        { image: "/checkout/pair.focus.png", alt: "Before, after and diff of a checkout. The total drops from $60 to $54 and the Pay now button moves right.", width: 735, height: 126 },
        "In this [checkout example](/examples/visual-diff), a price change also nudged the payment button. The report counts 3,990 changed pixels. It attributes 3,875 of them to a button that moved exactly 36 pixels right and the other 115 to the price. A reviewer can accept the new price and send the button back.",
        "Comparing those two images takes about 13 milliseconds on my laptop. Getting the images takes longer. In a recent run on ci-kit’s own repo, the screenshot job took 90 seconds: 38 to build the site and Storybook at both commits, and 33 to capture and compare. Saved baselines would avoid building the old version again, but then I’d need somewhere to keep them. Rebuilding both commits costs some runner time and leaves nothing to store.",
      ],
    },
    {
      title: "Two more turned up",
      blocks: [
        "Once I noticed the pattern, a PR linter was the next candidate. Most of what I want from one has a yes-or-no answer. Did someone leave a debug log in? Did the price calculation change without its test? Plain rules handle those. ci-kit’s own repo runs 16 of them, and checking a seven-file change takes about 80 milliseconds.",
        "A few questions need judgment, like whether a change alters behavior that no test covers. For those, the linter can send the changed lines to a decision model like Jev, directly or through Vercel AI Gateway. It asks the yes-or-no questions in one batch and gets a score for each. I set the weights and the failing score in a YAML file, and I don’t pay a full LLM to write an essay on every pull request.",
        "The third tool is a PR brief that tells a reviewer where to start. When I added a monthly data job to ci-kit, the [pull request](https://github.com/liorheber/ci-kit/pull/62) touched 26 files. The brief put one line of one workflow file at the top because it granted write permission, with the note “Trace who can trigger this job.” It found that by reading the diff, without a model.",
      ],
    },
    {
      title: "Four questions before I build",
      blocks: [
        { list: [
          "**Does it have to remember anything between runs?** Baselines, history and user accounts need a database. Buy it.",
          "**What happens if it’s down for a day?** If customers notice or someone gets paged, buy it.",
          "**Would we know when it’s wrong?** If it takes a specialist to tell, pay the specialist.",
          "**Does CI already have the input?** A diff, a build folder or a test log is enough to start building.",
        ] },
        "In short, if it’s stateless and CI already has the input, build it. If it has to remember things or stay up, buy it.",
        "Visual testing can land on either side. ci-kit compares two commits in Chrome, which covers what I need. If you need Firefox and Safari with a saved baseline for each, [Chromatic](https://www.chromatic.com/docs/browsers/) does that, and I’d pay for it before I’d build it.",
      ],
    },
    {
      title: "What it costs to own",
      blocks: [
        "The best argument against all this is maintenance. Codacy [put it well](https://blog.codacy.com/why-engineering-teams-keep-building-in-house-ai-code-review-tools-and-what-it-really-costs) in November: “LLMs made internal AI code review tools easy to prototype. They did, however, not make them easy to operate.” They sell the alternative, but I agree with them, and it’s why I stop at stateless tools. GenAI cuts the cost of writing the code. Having no state cuts the cost of keeping it, because there’s no database to migrate and no server to patch or get paged about.",
        "Some upkeep remains. Dependencies age, Chrome and GitHub Actions change, and bugs turn up. Open source doesn’t get you out of that either. [Lost Pixel](https://github.com/lost-pixel/lost-pixel), an open-source visual testing tool, is now archived.",
        "Easy building also makes it easy to build too much. ci-kit’s first commit had three tools. Version 0.5.0 has seven, and the binary went from about 8 MB to between 11 and 12 MB in a single release. Each new tool has to pass the same four questions, or I’ve started building the kind of product I said I’d rather buy.",
        "What keeps me comfortable is how cheap it is to leave. Each check is a few lines in a workflow file, pinned to a version. If one stops being useful, I can delete those lines without exporting data or closing an account.",
      ],
    },
    {
      title: "Try it on one pull request",
      blocks: [
        "ci-kit is MIT licensed. Engineers and coding agents run the same commands locally that GitHub Actions runs, and all seven tools work without a model key.",
        "Copy [this workflow file](https://github.com/liorheber/ci-kit/blob/main/internal/initcmd/templates/ci-kit.yml) to `.github/workflows/ci-kit.yml` and open a pull request. You’ll get the brief, the lint results and a preview of your release notes.",
        "Where are you drawing the build-versus-buy line for your engineering tooling this year? And what’s one small SaaS tool you think belongs back inside your CI pipeline?",
      ],
    },
  ],
};

// Links and images need the full address once the text leaves the site.
const absolute = (text: string) => text.replaceAll("](/", `](${SITE}/`);

function blockMarkdown(block: Block) {
  if (typeof block === "string") return absolute(block);
  if ("list" in block) return block.list.map((item, i) => `${i + 1}. ${absolute(item)}`).join("\n");
  if ("image" in block) return `![${block.alt}](${SITE}${block.image})`;
  throw new Error("Essays support text, lists and images");
}

export function essayMarkdown({ title, summary, essay, sections }: Article) {
  return [
    "# " + title, summary, ...essay!.intro.map(blockMarkdown),
    ...sections.flatMap(section => ["## " + section.title, ...section.blocks.map(blockMarkdown)]),
  ].join("\n\n") + "\n";
}
