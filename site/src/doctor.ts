import { ACTION_REF } from "./data";

export const DOCTOR_INLINE = `- if: failure()
  uses: liorheber/ci-kit/actions/ci-doctor@${ACTION_REF}`;
export const DOCTOR_WATCHDOG = "ci-kit init --ci-doctor --remember";
export const DOCTOR_AI_WATCHDOG = "ci-kit init --ci-doctor --ai --remember --retention-days 90";

export const DOCTOR_OFFLINE = `printf '%s\\n' '--- FAIL: TestInvoice (0.02s)' \\
  '    invoice_test.go:42: got 13, want 12' |
  ci-kit ci-doctor --log - --json`;

export const providers = {
  vercel: { name: "Vercel AI Gateway", role: "Diagnosis + Jev", secret: "AI_GATEWAY_API_KEY" },
  openai: { name: "OpenAI", role: "Diagnosis + advice", secret: "OPENAI_API_KEY" },
  anthropic: { name: "Anthropic", role: "Diagnosis + advice", secret: "ANTHROPIC_API_KEY" },
  typesafe: { name: "TypeSafe", role: "Jev scoring", secret: "TYPESAFE_API_KEY" },
} as const;
export type Provider = keyof typeof providers;

export function doctorInline(provider: Provider) {
  const { secret } = providers[provider];
  const input = secret.toLowerCase().replaceAll("_", "-");
  return `${DOCTOR_INLINE}
  with:
    ai: 'true'
    ${input}: \${{ secrets.${secret} }}
    memory: read`;
}

export function doctorInvestigation(provider: Provider) {
  const parts = ["ci-kit ci-doctor", "--repo OWNER/REPO", "--run 123", "--ai", "--history"];
  if (provider !== "typesafe") parts.push("--source");
  if (provider === "typesafe") parts.push("--llm off", "--jev typesafe");
  if (provider === "openai" || provider === "anthropic") parts.push(`--llm ${provider}`, "--jev off");
  return [...parts, "--json"].join(" \\\n  ");
}

export const DOCTOR_AI = doctorInline("vercel");
export const DOCTOR_INVESTIGATE = doctorInvestigation("vercel");
