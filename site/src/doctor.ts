import { ACTION_REF } from "./data";

export const DOCTOR_INLINE = `- if: failure()
  uses: liorheber/ci-kit/actions/ci-doctor@${ACTION_REF}`;
export const DOCTOR_WATCHDOG = "ci-kit init --ci-doctor --remember";

export const DOCTOR_OFFLINE = `printf '%s\\n' '--- FAIL: TestInvoice (0.02s)' \\
  '    invoice_test.go:42: got 13, want 12' |
  ci-kit ci-doctor --log - --json`;
