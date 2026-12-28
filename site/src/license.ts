import type { Doc } from "./docs";
import { REPO } from "./data";
import { sourceInstall } from "./onboarding";
import template from "./templates/license.yml?raw";
import { firstRun } from "./workflows";

export const fontPolicy = `license:
  requirements:
    - Allow commercial use.
  obligations:
    attribution: warn`;

export const examplePolicy = `version: 1
license:
  context: We sell a desktop app.
  allow: [MIT]
  deny: [UNLICENSED]
  requirements:
    - Allow commercial use.
    - Permit redistribution in the app.
  obligations:
    attribution: warn
    include_license: allow
    disclose_modifications: deny
  unknown: review`;

export function licenseWorkflow(sha = "", strict = false, full = false) {
  if (sha && !/^[a-f0-9]{40}$/i.test(sha)) throw new Error("Expected a reviewed 40-character commit SHA");
  return (sha ? template.replace(/license@[a-f0-9]{40}/, "license@" + sha).replace("version: v0.6.1", "version: source") : template)
    + (strict ? '          strict: "true"\n' : "")
    + (full ? '          base: ""\n' : "");
}

export const licenseCommands = {
  inventory: {
    code: "ci-kit schema license\n" + firstRun.license,
    hint: "Inspect all supported dependencies. Without a policy, expect reviews for unapproved licenses.",
  },
  changes: {
    code: "ci-kit license --offline --base origin/main --json",
    hint: "Replace origin/main with your PR base. Include uncommitted changes in the working tree.",
  },
  strict: {
    code: "ci-kit license --offline --strict --json",
    hint: "Fail on unresolved reviews and gaps as well as blocked dependencies.",
  },
};

export const licenseDoc: Doc = {
  id: "license",
  title: "License",
  summary: "ci-kit checks Go and npm dependency licenses against your policy offline. It flags prohibited terms and lists gaps when local evidence is missing.",
  tip: "In the receipt app, the oldest font package has no license text. It needs review even if the scan exits successfully.",
  sections: [
    {
      title: "Build from source",
      aliases: "install CLI quickstart offline license licence",
      blocks: [
        "[Install v0.5.0 or later](/docs/cli#install-locally) and put the binary on PATH. To build from a trusted [ci-kit checkout](" + REPO + ") instead, use Go 1.22.2 or later.",
        { title: "ci-kit checkout", code: sourceInstall },
        "Start in the project root. The default scan reads the working tree, installs nothing and makes no model calls.",
        { title: "Target repository", code: licenseCommands.inventory.code },
        "Check `manifests[]`, `summary.checked` and `gaps[]` first. Go uses direct and indirect requirements from `go.mod` and local evidence from vendor directories or the module cache. For npm, use `package-lock.json` v2 or v3 and matching installed packages for license text. A manifest alone can miss transitive dependencies.",
        "[Select a local check](/#start/license/cli) · [Copy a read-only agent prompt](/#start/license/agents) · [Full command reference](" + REPO + "/blob/main/docs/license.md)",
      ],
    },
    {
      title: "Check a receipt font",
      aliases: "dependency transitive commercial use attribution",
      blocks: [
        "A checkout app uses a PDF library that pulls in a font. Select a version to compare its terms against the same policy. The packages, terms and Jev results are fictional.",
        { example: "license" },
      ],
    },
    {
      title: "Define a policy",
      aliases: "YAML allow deny SPDX requirements obligations unknown context",
      blocks: [
        "Describe how you use and distribute the product. Merge the `license` section into the existing policy. Replace the example decisions with ones your team has reviewed.",
        { title: ".ci-kit.yml", code: examplePolicy },
        {
          headers: ["Setting", "What it does"],
          rows: [
            ["`deny`", "Block exact identifiers or expressions locally. A denied license always blocks."],
            ["`allow`", "Preapprove an exact match for YAML requirements. Unverified variants of recognized forms need review. Explicit command-line questions and configured obligations still apply."],
            ["`requirements`", "State up to 16 conditions in plain language. A violation blocks. An unanswered condition needs review."],
            ["`obligations`", "For each duty, choose `allow` to record it, `warn` to call it out or `deny` to block if required. These checks need Jev."],
            ["`unknown`", "Use `review` to surface unresolved cases or `fail` to make them fail CI."],
          ],
        },
        "For local checks only, omit natural-language questions and obligations. Use reviewed identifiers in `allow` and `deny`. Unrecognized terms need review. Use `--config` to select another policy file.",
        { title: "Offline policy example", code: "version: 1\nlicense:\n  allow: [MIT]\n  deny: [UNLICENSED]\n  unknown: review" },
      ],
    },
    {
      title: "Review terms with Jev",
      aliases: "AI privacy TypeSafe Vercel confidence context cost key",
      blocks: [
        "Use `--ai` only when authorized to send license text, product context and policy questions to the provider. Review those files for private material first. Use a trusted checkout. Keep credentials out of YAML and fork jobs.",
        "Set `TYPESAFE_API_KEY` or `JEV_API_KEY` for TypeSafe, or `AI_GATEWAY_API_KEY` for Vercel AI Gateway. Choose `--provider typesafe`, `vercel` or `auto`. Provider calls may cost money.",
        { title: "Authorized review", code: `ci-kit license --ai --provider typesafe --json \\
  --context "We sell a desktop app." \\
  --require "Permit bundling the library in the installer."` },
        "Repeat `--require` to add conditions even for preapproved licenses. Use `--context` to override the product description. Preview the distinct request count offline in `decision.planned`. Identical texts can share a decision within a scan. Texts over 32 KiB stay local. Answers below 0.80 confidence need review. The default budget is 50 requests. Set `--max-requests` from 1 to 500.",
        "Missing credentials, unavailable evidence and uncertain answers leave checks unresolved. Inspect `decision.requests`, `decision.skip_reason` and each dependency’s reasons. Verify findings against the original terms before making a release decision.",
      ],
    },
    {
      title: "Read the JSON",
      aliases: "exit codes findings evidence strict coverage review confidence",
      blocks: [
        "Read `status` alongside `ok`. A review can exit 0. A blocked dependency exits 1. With `--strict` or `unknown: fail`, unresolved reviews and coverage gaps also exit 1. On exit 2, read the error on stderr.",
        { title: "Show decisions that need attention", code: `(
  report=$(mktemp) || exit 2
  code=0
  ci-kit license --offline --json > "$report" || code=$?
  if [ "$code" -lt 2 ]; then
    jq '{status, summary, gaps, decision, attention: [
      .dependencies[] | select(.status != "allowed" or (.warnings | length) > 0)
    ]}' "$report"
  fi
  rm -f "$report"
  exit "$code"
)` },
        "Compare `summary.total` with `summary.checked`. Follow `dependencies[].manifest` and `source` to the package and its terms. Check `reasons[]`, `checks[]`, `obligations[]` and `warnings[]` separately. A missing result is never evidence that an obligation is absent.",
        "Inspect each check’s `result` and `confidence`. Verify `line` and `evidence` against the full license when available. For local review use `--markdown` or `--report-dir` for Markdown and light and dark SVGs.",
        "To prepare a third-party notices draft, run a full scan and choose a new output path. Check `notices.missing`, attribution and license text by hand before distribution. The draft may include blocked packages.",
        { title: "Local draft", code: "ci-kit license --offline --notices THIRD_PARTY_NOTICES.md --json" },
      ],
    },
    {
      title: "GitHub Actions",
      aliases: "CI pull request PR diff branch summary workflow",
      blocks: [
        "The [License action](" + REPO + "/tree/main/actions/license) is pinned to a reviewed commit. This workflow verifies the v0.6.1 binary, uses read-only permissions and makes no model calls.",
        { title: ".github/workflows/license.yml", code: licenseWorkflow() },
        "The action compares the checkout with the PR base. For a local comparison, use your verified base in place of `origin/main`.",
        { title: "Changed dependencies", code: licenseCommands.changes.code },
        "When adopting or changing policy, check all dependencies with `base: \"\"`. Protect the policy and workflow against unreviewed edits. A fresh runner can lack installed license files. Review coverage in the job summary before enabling `strict`.",
        "[Configure the workflow](/#start/license) · [Inputs and outputs](" + REPO + "/blob/main/actions/license/README.md)",
      ],
    },
  ],
};
