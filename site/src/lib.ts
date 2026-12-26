export function copyText(value: string) {
  return navigator.clipboard.writeText(value);
}

export function weightedScore(
  questions: { weight: number; probability: number; invert: boolean }[],
) {
  let num = 0;
  let den = 0;
  for (const q of questions) {
    const value = q.invert ? 1 - q.probability : q.probability;
    num += q.weight * value;
    den += q.weight;
  }
  return den === 0 ? 0 : num / den;
}

export function gate(score: number, fail: number, warn: number) {
  if (score >= fail) return "fail" as const;
  if (score >= warn) return "warn" as const;
  return "pass" as const;
}

export function annotation(
  severity: "error" | "warning",
  file: string,
  line: number,
  message: string,
) {
  if (line > 0) {
    return `::${severity} file=${file},line=${line}::${message}`;
  }
  return `::${severity} file=${file}::${message}`;
}
