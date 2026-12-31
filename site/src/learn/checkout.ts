import type { Article } from "./types";

export const checkout: Article = {
  slug: "github-actions-checkout-sha",
  title: "Which SHA does GitHub Actions check out for a PR?",
  searchTitle: "GitHub Actions checkout SHA vs. PR head",
  tool: "pr-brief",
  byline: "actions/checkout v7.0.1",
  card: {
    title: "Which commit did CI test?",
    takeaway: "Check the merge SHA, the PR head and the files that actually changed.",
    image: "/share/checkout-sha.jpg",
  },
  summary: "On an open, mergeable pull request, actions/checkout selects a temporary merge by default. Compare it with the PR head and fix a missing commit before you retry.",
  sections: [
    {
      title: "Why does the SHA differ from my commit?",
      blocks: [
        "You push a commit, open the CI check and see a SHA you never pushed. On a `pull_request` run, GitHub creates a commit to see how the proposed change works with the target branch. The default checkout puts that merge on disk.",
        {
          headers: ["What you want to check", "Which value to use"],
          rows: [
            ["The combined code", "`GITHUB_SHA` identifies the temporary merge for this event. Keep the default checkout for integration tests."],
            ["The exact commit the contributor pushed", "`github.event.pull_request.head.sha` identifies the source tip when the event fired."],
            ["The target branch at the time", "`github.event.pull_request.base.sha` records the target tip. The branch may have advanced since then."],
            ["The files the next step will read", "`git rev-parse HEAD` shows the checked-out commit. A later checkout can change it."],
          ],
        },
        "These rules apply to an open, mergeable PR. A push, a closed PR or a merge queue can give the same variables different meanings. Check [GitHub’s event reference](https://docs.github.com/en/actions/reference/workflows-and-actions/events-that-trigger-workflows#pull_request) before reusing the workflow.",
      ],
    },
    {
      title: "Print the SHAs and verify the history",
      blocks: [
        "Save this as a separate workflow. It prints commit IDs and a change count without running project scripts. The default [actions/checkout](https://github.com/actions/checkout/tree/v7.0.1) fetches one commit. Here `fetch-depth: 0` brings in the history needed to find where the branches diverged.",
        {
          title: ".github/workflows/check-commit.yml",
          code: `name: Check PR commits
on: pull_request
permissions:
  contents: read

jobs:
  compare:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1 # v7.0.1
        with:
          fetch-depth: 0
          persist-credentials: false
      - name: Compare the checkout with the event
        shell: bash
        env:
          BASE_SHA: \${{ github.event.pull_request.base.sha }}
          HEAD_SHA: \${{ github.event.pull_request.head.sha }}
        run: |
          echo "event=$GITHUB_SHA"
          echo "checkout=$(git rev-parse HEAD)"
          echo "base=$BASE_SHA"
          echo "head=$HEAD_SHA"
          echo "shallow=$(git rev-parse --is-shallow-repository)"
          git cat-file -e "$BASE_SHA^{commit}"
          git cat-file -e "$HEAD_SHA^{commit}"
          common=$(git merge-base "$BASE_SHA" "$HEAD_SHA")
          echo "common=$common"
          git diff --shortstat "$common" "$HEAD_SHA" --`,
        },
        "Expect `checkout` to match `event` and `shallow` to be `false`. The two `cat-file` checks fail the step if either commit is missing. The final line counts changes the contributor made since the common ancestor. An empty diff prints no statistics.",
        "To test the contributor’s exact revision, add the following line under the checkout step’s existing `with:` key. Now `checkout` should match `head`. The event’s `GITHUB_SHA` stays the same.",
        { title: "Workflow input", code: "ref: ${{ github.event.pull_request.head.sha }}" },
      ],
    },
    {
      title: "Fix a missing commit or an unexpected diff",
      blocks: [
        {
          headers: ["Symptom", "What to check next"],
          rows: [
            ["`fatal: bad object` or `fatal: bad revision`", "Run the two commit checks above in the failing job. If the clone is shallow, increase the depth or fetch full history. If a SHA is still missing, verify the repository and event that supplied it."],
            ["`fatal: Not a valid object name`", "In a depth-one clone of our test merge, `cat-file` failed on the base SHA. With both histories present, the same step found the common ancestor."],
            ["`fatal: ambiguous argument 'HEAD^'`", "A one-commit checkout may have no visible parent. Even with history, the first parent of a merge is a poor substitute for the explicit PR head."],
            ["`no merge base`", "Both tips can exist while their shared ancestor is missing. Check the depth first, then confirm that the two histories are related."],
            ["`detached HEAD`", "Checking out a specific commit can leave Git off a named branch. Tests can still read the files. Verify the SHA before changing the checkout."],
          ],
        },
        "In a local Git repository, we added `README.md` on main and `price.ts` on a separate branch. Comparing the two tips directly showed a deletion for `README.md` and an addition for `price.ts`. The contributor never touched the README. A [three-dot diff](https://git-scm.com/docs/git-diff) started at the common ancestor and showed only `price.ts`.",
        {
          title: "Compare both views in the same Bash step",
          code: `git diff --name-status "$BASE_SHA" "$HEAD_SHA" --
git diff --name-status "$BASE_SHA...$HEAD_SHA" --`,
        },
        "If the second command gives the expected files, keep the merge checkout for integration tests and pass the two PR commits to your review tool. With [ci-kit installed](/docs/cli#install-locally), run this in the same environment.",
        { title: "Review the contributor’s changes", code: 'ci-kit pr-brief --base "$BASE_SHA" --head "$HEAD_SHA" --json' },
        "Our [PR Brief](/docs/pr-brief) listed only `price.ts` in `brief.review_plan`. Check your own review targets against the three-dot diff. Then [trace a price change to its tests](/examples/pr-brief). If checkout succeeded and a later step failed, [find the first error in the run log](/learn/diagnose-github-actions).",
      ],
    },
  ],
};
