export interface Counts {
  sampled: number;
  runs: number;
  initialFailures: number;
  retriedFailures: number;
  recovered: number;
  finalFailures: number;
  reruns: number;
}

export interface Snapshot {
  month: string;
  collectedAt: string;
  version: number;
  limitPerRepo: number;
  repositories: (Counts & { repo: string })[];
}

const files = import.meta.glob<Snapshot>("./snapshots/*.json", { eager: true, import: "default" });
export const months = Object.values(files).sort((a, b) => b.month.localeCompare(a.month));
export const latest = months[0];

export function sum(rows: Counts[]): Counts {
  const total = { sampled: 0, runs: 0, initialFailures: 0, retriedFailures: 0, recovered: 0, finalFailures: 0, reruns: 0 };
  for (const key of Object.keys(total) as (keyof Counts)[])
    total[key] = rows.reduce((n, row) => n + row[key], 0);
  return total;
}

export const number = (value: number) => value.toLocaleString("en-US");
export const percent = (n: number, d: number) => d ? (100 * n / d).toFixed(1) + "%" : "N/A";
export const period = (month: string) => new Date(month + "-01T00:00:00Z")
  .toLocaleDateString("en-US", { timeZone: "UTC", month: "long", year: "numeric" });
export const download = (month: string, ext: "csv" | "json") => "/reports/actions/" + month + "." + ext;

export function finding(snapshot: Snapshot) {
  const { runs, initialFailures, retriedFailures, recovered } = sum(snapshot.repositories);
  return `In ${period(snapshot.month)}, ${number(initialFailures)} of ${number(runs)} eligible GitHub Actions runs failed initially (${percent(initialFailures, runs)}). ` +
    (retriedFailures ? `Of the ${number(retriedFailures)} retried failures, ${number(recovered)} passed on their latest attempt (${percent(recovered, retriedFailures)}).` :
      "None of the initial failures were rerun.");
}
