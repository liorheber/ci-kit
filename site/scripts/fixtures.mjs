// Regenerate the checkout report and both diff PNGs from the committed inputs.
// Run from site/ with the v0.3.0 CLI on PATH or CI_KIT_BIN set.
import { spawnSync } from "node:child_process";
import { writeFileSync } from "node:fs";
import { resolve } from "node:path";

const binary = process.env.CI_KIT_BIN ? resolve(process.env.CI_KIT_BIN) : "ci-kit";
const result = spawnSync(
  binary,
  ["visual-diff", "--json", "--base-png", "before.png", "--head-png", "after.png", "--output-dir", "."],
  { cwd: "public/checkout", encoding: "utf8" },
);
if (result.error) throw result.error;
// Exit 1 is the expected over-limit result. Keep its JSON.
if (result.status !== 1) throw Error(result.stderr || "Expected a failing checkout comparison.");
const report = JSON.parse(result.stdout);
const [pair] = report.results;
if (pair.status !== "fail" || pair.regions.length !== 2 || !pair.regions[0].shift || !pair.focus_png) {
  throw Error("Expected a shifted button, a price change and a focus PNG. Review the example.");
}
writeFileSync("src/checkout.json", JSON.stringify(report, null, 2) + "\n");
