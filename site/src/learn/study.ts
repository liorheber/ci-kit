import type { Article } from "./types";

export const study: Article = {
  slug: "go-test-discovery",
  title: "Can PR Brief find the Go test that changed?",
  tool: "pr-brief",
  summary:
    "In 10 commits across two Go repositories, ci-kit v0.5.0 linked the changed test file directly 8 times. It offered a directory hint once and missed one file. Both exceptions involved tests named differently from the source.",
  sections: [
    {
      title: "What a filename alone would have found",
      blocks: [
        "For each commit, we asked whether a reviewer starting at the changed Go source file could find the edited test file in PR Brief’s review plan. We also tried the simplest possible rule. For a change in `foo.go`, look for `foo_test.go` in the same directory.",
        {
          headers: ["Repository", "Filename pairs", "Direct links", "Hint only", "Missed"],
          rows: [
            ["[ci-kit](https://github.com/liorheber/ci-kit/tree/e863c1246edaaaa440564e5347946db725864e55)", "4 of 5", "4 of 5", "0", "1"],
            ["[google/uuid](https://github.com/google/uuid/tree/0f11ee6918f41a04c201eceeadf612a377bc7fbc)", "4 of 5", "4 of 5", "1", "0"],
          ],
        },
        "The filename rule found the same eight files as PR Brief’s direct links. The one extra lead came from `nearby_test`. We counted that separately because sharing a directory says little about what a test exercises.",
        "[Inspect the ten results](/reports/v0.5.0/go-test-discovery.json) to see the commit links, exact paths, test status and scan limits.",
      ],
    },
    {
      title: "Why did a real test show up as unchanged?",
      blocks: [
        "In [ci-kit commit d43f15d](https://github.com/liorheber/ci-kit/commit/d43f15d28b17fc834f89e78209f3756d6c39dbdb), the workflow upgrade logic changed in `init.go`. PR Brief linked the existing `init_test.go` and returned `unchanged`. That status described the file it matched.",
        "The same commit added [TestTwoCheckWorkflowUpgrade](https://github.com/liorheber/ci-kit/blob/d43f15d28b17fc834f89e78209f3756d6c39dbdb/internal/initcmd/workflow_test.go#L212-L225) in `workflow_test.go`. Its assertions check that switching modes upgrades an exact template while preserving a customized one. Neither the direct links nor the directory hint identified this file.",
        "Before asking an author for more tests, check the other files in the diff. In a ci-kit clone containing that commit, compare the review plan for `init.go` with the test changes Git shows.",
        {
          title: "Inspect the change in a ci-kit clone",
          code: "ci-kit pr-brief --base d43f15d^ --head d43f15d --json\ngit diff d43f15d^ d43f15d -- internal/initcmd/workflow_test.go",
        },
      ],
    },
    {
      title: "When is a directory hint useful?",
      blocks: [
        "In [google/uuid commit a2b2b32](https://github.com/google/uuid/commit/a2b2b32373ff0b1a312b7fdf6d38a977099698a6), the implementation changed in `version7.go`. PR Brief reported `no_match` and pointed to `uuid_test.go` as a nearby file. [TestVersion7Monotonicity](https://github.com/google/uuid/blob/a2b2b32373ff0b1a312b7fdf6d38a977099698a6/uuid_test.go#L887-L897) checks that each new UUID sorts after its predecessor.",
        "Even a direct match needs inspection. Another commit edited `uuid.go` and `uuid_test.go`, but the new [Strings benchmark](https://github.com/google/uuid/blob/cd5fbbdd02f3e3467ac18940e07e062be1f864b4/uuid_test.go#L737-L750) calls the method without asserting its return value. A reviewer still needs to check what protects the result.",
      ],
    },
    {
      title: "How to reproduce the study",
      blocks: [
        "We followed the first parent from ci-kit v0.5.0 and google/uuid v1.6.0, skipping merges. In each history we took the first five commits that changed exactly one Go source file and one `_test.go` file. Other file types did not affect selection. We compared each commit with its parent.",
        "For the source file’s entry in `brief.review_plan`, a direct hit required the exact changed test path in `tests`. A hint required that path in `nearby_test` alone. Anything else counted as a miss. All ten scans reported `scan_limited: false`.",
        "Use Git, Python 3.9 or later and the [official ci-kit v0.5.0 binary](https://github.com/liorheber/ci-kit/releases/tag/v0.5.0) on your PATH. Save the [reproduction script](/reports/v0.5.0/reproduce.py) as `reproduce.py` and the [reference results](/reports/v0.5.0/go-test-discovery.json) as `go-test-discovery.json`. Inspect the script before running it.",
        {
          title: "Compare the reports on macOS or Linux",
          code: "python3 reproduce.py > run.json\ndiff -u go-test-discovery.json run.json",
        },
        "Git downloads both public histories into temporary directories. [PR Brief](/docs/pr-brief) reads the commits locally. No project tests or model calls run. Two runs produced identical JSON. If your results match, `diff` prints nothing.",
        "This small sample includes ci-kit’s own code and favors simple changes. It measures file discovery only. It cannot tell you how often tests pass, whether they cover a change or how the tool performs on larger pull requests.",
      ],
    },
  ],
};
