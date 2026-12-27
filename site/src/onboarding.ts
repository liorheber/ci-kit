import { REPO } from "./data";

export const agentGuide = REPO + "/blob/main/AGENTS.md";
export const agentSkill = REPO + "/blob/main/skills/ci-kit/SKILL.md";
export const providerHelp =
  "https://docs.github.com/en/actions/security-for-github-actions/security-guides/using-secrets-in-github-actions#creating-secrets-for-a-repository";
export const sourceInstall = "go install ./cmd/ci-kit";

export const setupPrompt = `Set up ci-kit in this repository using ${agentGuide} and ${agentSkill}.

Inspect the repository instructions, working tree, existing CI jobs and policies first. If ci-kit is installed, check ci-kit schema init for --dry-run. If supported, preview with ci-kit init --dry-run --json. Inspect files[].action and preview before applying changes. Otherwise inspect manually and use the standalone offline workflow at ${REPO}/blob/main/internal/initcmd/templates/ci-kit.yml for .github/workflows/ci-kit.yml.

Preserve existing work and legacy policies. Use a single PR workflow for PR Brief, Lint, an independent read-only Release preview and a final CI Doctor step with if: failure() and actions: read in each job. Compare the proposed file with the standalone workflow even if preview is available. Merge missing checks without duplicating jobs. Keep publishing, labels, history writes and recovery off. Keep model calls off. Allow sticky PR comments only on trusted same-repository PRs. Keep forks and Dependabot on local checks without keys or comments. Preserve the pinned revisions, full history and disabled credential persistence.

Verify PR brief and lint against a real committed diff using the actual PR base. Verify both commits exist. Run ci-kit pr-brief --base "$base" --json and ci-kit lint --base "$base" --offline --explain --json after setting base to the verified ref. If there is no checked-in policy, use the workflow's temporary presets with --config. Keep stdout on exit 0 or 1 and read JSON errors from stderr on exit 2. Report files changed, findings, rule coverage and skipped checks, including any unavailable tooling. Suggest up to three improvements grounded in files or review history.

Do not push, publish, enable AI or make automated repairs.`;
