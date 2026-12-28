import type { Article } from "./types";

export const comparisons: Article[] = [
  {
    slug: "ci-kit-vs-chromatic-vs-percy",
    title: "ci-kit vs Chromatic vs Percy for visual testing",
    tool: "visual-diff",
    summary:
      "Choose ci-kit to compare screenshots on your own runner, Chromatic to review Storybook changes against branch baselines, or Percy to check a page across browsers and widths.",
    sections: [
      {
        title: "Where does the screenshot come from?",
        blocks: [
          "Suppose the checkout total changes from $60 to $54 and the payment button moves. A component story can isolate the button. A browser test can capture the entire checkout after applying a coupon. If you already have both PNGs, compare them directly.",
          {
            headers: ["Tool", "What you set up", "Where the comparison runs"],
            rows: [
              ["ci-kit", "Two PNGs, or two Storybook builds and Chrome", "Your machine or CI runner"],
              ["Chromatic", "Storybook, the Chromatic CLI and a project token", "Cloud browsers compare stories with saved baselines"],
              ["Percy", "A Percy SDK snapshot in a browser test", "Percy renders the page at the selected widths in each browser"],
            ],
          },
          "These are common setups. For the [Chromatic Storybook workflow](https://docs.chromatic.com/docs/quickstart/), the CLI uploads your build. The [Percy web SDK](https://www.browserstack.com/docs/percy/integrate/percy-sdk-workflow) captures the page’s DOM and assets for remote rendering. Use synthetic customer data and check which assets your build includes before uploading.",
        ],
      },
      {
        title: "What does a local comparison catch?",
        blocks: [
          "Save the [before PNG](/checkout/before.png) and [after PNG](/checkout/after.png) in the same folder. With [ci-kit installed](/docs/cli#install-locally), run this command there. PNG mode needs no repository, browser or account.",
          {
            title: "Compare checkout screenshots",
            code: "ci-kit visual-diff --base-png before.png --head-png after.png --json",
          },
          "Expect exit 1. Of 3,990 changed pixels, 3,875 belong to the button that moved 36 pixels right. The other 115 belong to the price. The [focused crop](/checkout/pair.focus.png) helps explain the larger change. The [full diff](/checkout/pair.diff.png) shows both.",
          "A blanket allowance of 4,000 pixels would pass this pair and hide the unwanted shift. Fix the layout, capture it again and review the remaining price change before replacing the baseline.",
        ],
      },
      {
        title: "How much will the next browser cost?",
        blocks: [
          "ci-kit has no screenshot fee. You manage the baselines and cover any runner and artifact storage costs. Its built-in Storybook capture uses Chrome or Chromium. To cover another engine, capture matching PNGs yourself.",
          "[Chromatic pricing](https://www.chromatic.com/pricing) lists 5,000 billed snapshots a month on Free with Chrome. Starter lists $179 a month for 35,000 billed snapshots and adds browsers. TurboSnap can reuse snapshots, so count billed usage when estimating costs.",
          "[Percy billing](https://www.browserstack.com/docs/percy/overview/plans-and-billing) includes 5,000 free screenshots a month. Each browser and width combination counts separately. At 25 pages, two browsers and three widths, a full run uses 150 screenshots. Running that suite 40 times would use 6,000. Check [paid quotas and overages](https://www.browserstack.com/pricing?product=percy) before enabling every branch.",
          "Prices checked in December 2026. Try one intentional change and one accidental shift in your own project. Record which a reviewer noticed, how long approval took and how many images the run consumed.",
        ],
      },
    ],
  },
  {
    slug: "ci-kit-vs-danger-js",
    title: "ci-kit vs Danger JS for pull request rules",
    tool: "lint",
    summary:
      "Use ci-kit Lint for rules about changed files and added lines that you can check offline. Choose Danger JS when the decision depends on PR metadata, plugins or custom code.",
    sections: [
      {
        title: "Can you decide from the Git diff alone?",
        blocks: [
          "Consider two requests from a checkout team. Every price change needs a test edit. Every emergency price fix also needs a link to its incident. The first check needs file paths. The second needs to know how the PR was labeled and what the author wrote.",
          {
            headers: ["Decision", "ci-kit Lint", "Danger JS"],
            rows: [
              ["How to write a rule", "Declare paths and conditions in YAML", "Write a JavaScript or TypeScript Dangerfile"],
              ["What to inspect", "Committed changes and the checked-out policy", "Git changes, PR metadata and plugin results"],
              ["How to explain it", "Inspect the rule trace, evidence and skipped checks", "Write the failure or warning message in your rule"],
            ],
          },
        ],
      },
      {
        title: "Require a test change with ci-kit",
        blocks: [
          "Save this as a separate policy in a checkout with the paths shown, or adapt both paths to your project. Only a change to the named test file satisfies this rule.",
          {
            title: "price-policy.yml",
            code: `version: 1
pairs:
  - id: checkout-tests
    when_changed: ["src/checkout/price.ts"]
    require_changed: ["src/checkout/price.test.ts"]
    message: Cover the price change with a checkout test.`,
          },
          "With [ci-kit installed](/docs/cli#install-locally), fetch the PR target and replace `origin/main` if needed. Both revisions must exist locally.",
          {
            title: "Check the policy and the committed diff",
            code: `ci-kit lint --validate-config --config price-policy.yml --json
ci-kit lint --config price-policy.yml --base origin/main --offline --explain --json`,
          },
          "A commit changing only `price.ts` should exit 1 with a missing companion finding. Add a test for a guest, commit it and run lint again. Look for `pass` on `checkout-tests`. A skipped rule did not check the price change.",
          "The rule checks paths. Even deleting the test file counts as a change. Run the tests separately and review removals. The [interactive lint example](/examples/lint) shows the missing test alongside a debug log.",
        ],
      },
      {
        title: "Check an emergency PR with Danger JS",
        blocks: [
          "For a GitHub project, add Danger as a development dependency and run `yarn danger ci` in a trusted CI job with appropriate GitHub access. This [Dangerfile](https://danger.systems/js/) reads labels and the PR description from [Danger’s GitHub API](https://danger.systems/js/reference).",
          {
            title: "dangerfile.ts",
            code: `import { danger, fail } from "danger"

const { labels } = danger.github.issue
const { body } = danger.github.pr
const emergency = labels.some(label => label.name === "emergency")
if (emergency && !body?.includes("https://incidents.example.com/")) {
  fail("Link the incident in the PR description.")
}`,
          },
          "Replace the example domain. Test an emergency PR with an empty description, then add the URL and rerun. The example checks for a URL prefix. If you need to confirm the incident exists, add a lookup with its own authorization and failure handling.",
          "Both [Danger JS](https://github.com/danger/danger-js) and [ci-kit](https://github.com/liorheber/ci-kit) are MIT licensed. Budget for CI time either way. The local ci-kit commands above need no token. A Dangerfile runs code and can call services, so review its dependencies and keep credentials out of untrusted PR jobs.",
        ],
      },
    ],
  },
  {
    slug: "ci-kit-vs-github-copilot-code-review",
    title: "ci-kit vs GitHub Copilot code review",
    tool: "pr-brief",
    summary:
      "Choose ci-kit PR Brief to trace a committed change to callers and tests offline. Choose GitHub Copilot code review for model-generated feedback and suggested fixes, including before you commit.",
    sections: [
      {
        title: "Who should get the discount?",
        blocks: [
          "A PR promises 10% off for members. The change multiplies every price by 0.9. A useful review has to establish who calls the function, which behavior the tests expect and where membership gets checked.",
          {
            headers: ["Task", "ci-kit PR Brief", "GitHub Copilot code review"],
            rows: [
              ["Start a review", "Compare two commits locally or add the GitHub Action", "Request a PR review on GitHub or review local edits in a supported IDE"],
              ["Follow a finding", "Inspect ranked paths, imports and recognized test assertions", "Read the explanation and inspect the suggested change in context"],
              ["Challenge the result", "Check for indirect callers and scan limits", "Test the suggestion and look for missed cases or false positives"],
            ],
          },
        ],
      },
      {
        title: "Trace the price change locally",
        blocks: [
          "Open the [checkout example](/examples/pr-brief) or run the following in your own repository with [ci-kit installed](/docs/cli#install-locally). Replace `origin/main` with the fetched PR target. Uncommitted edits are outside the comparison.",
          {
            title: "Read the review plan",
            code: "ci-kit pr-brief --base origin/main --head HEAD --json",
          },
          "In the example, the first entry in `brief.review_plan` points to line 3 of `price.ts`. Its callers include `cart.ts`, and an unchanged test expects `price(20)` to return 20. PR Brief found the assertion in source. It did not run the test.",
          "Follow the call from the cart. If a guest can reach the same calculation, add separate tests for the $20 guest price and the $18 member price. Check `brief.scan_limited` and look beyond direct imports before concluding you found every caller.",
        ],
      },
      {
        title: "When would you add Copilot?",
        blocks: [
          "If the discount crosses several modules, ask [Copilot code review](https://docs.github.com/en/copilot/concepts/agents/code-review) to review the PR. Its agentic features can gather wider repository context. Review any proposed membership check against the actual account model before applying it.",
          "Copilot can miss a bug or suggest an unnecessary change. For this PR, run both price tests even if the review reports no issues. For a repeatable requirement that price edits include test edits, use a [paired-file rule](/learn/ci-kit-vs-danger-js).",
        ],
      },
      {
        title: "What runs locally and what gets billed?",
        blocks: [
          "PR Brief’s default CLI analysis reads local Git objects without a model or subscription. Running the action uses CI time. Optional AI review shares selected metadata, including paths, and can incur provider fees. See [the PR Brief guide](/docs/pr-brief) before enabling it.",
          "Starting Copilot from an IDE can cover uncommitted changes. It still uses a model to process code and context. Check your organization’s policies and [GitHub’s data flow guidance](https://docs.github.com/en/copilot/responsible-use/agents) before reviewing sensitive repositories.",
          "In December 2026, [GitHub lists Copilot Pro](https://github.com/features/copilot/plans) at $10 USD per user per month. Reviews consume AI credits, and agentic features can use GitHub Actions minutes. Some organizations can pay for reviews for members without a seat. Check [review usage and billing](https://docs.github.com/en/copilot/concepts/agents/code-review#code-review-usage-and-billing) for the account that will pay.",
        ],
      },
    ],
  },
];
