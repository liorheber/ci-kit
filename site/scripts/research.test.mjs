import assert from "node:assert/strict";
import { readFileSync, readdirSync } from "node:fs";
import { test } from "node:test";
import { runnerImport } from "vite";

test("the research hub publishes the same counts in HTML, JSON, CSV and Dataset links", () => {
  const page = readFileSync("dist/data/index.html", "utf8");
  assert.ok(readFileSync("dist/index.html", "utf8").includes('href="/data"'));
  assert.ok(readFileSync("dist/llms.txt", "utf8").includes("](https://www.ci-kit.com/data)"));
  const dataset = JSON.parse(page.match(/<script type="application\/ld\+json">(.*?)<\/script>/s)[1]);
  const fields = ["repo", "sampled", "runs", "initialFailures", "retriedFailures", "recovered", "finalFailures", "reruns"];
  const files = readdirSync("src/research/snapshots").filter(path => path.endsWith(".json")).sort().reverse();
  assert.equal(dataset.distribution.length, 2 * files.length);
  for (const file of files) {
    const snapshot = JSON.parse(readFileSync("src/research/snapshots/" + file));
    const { month, repositories } = snapshot;
    assert.equal(file, month + ".json");
    const path = "/reports/actions/" + month;
    for (const ext of [".json", ".csv"]) {
      assert.ok(dataset.distribution.some(entry => entry.contentUrl === "https://www.ci-kit.com" + path + ext));
      assert.ok(page.includes('href="' + path + ext + '"'));
    }
    assert.deepEqual(JSON.parse(readFileSync("dist" + path + ".json")), snapshot);
    const csv = readFileSync("dist" + path + ".csv", "utf8").trim().split("\r\n");
    assert.equal(csv.shift(), ["month", ...fields].join(","));
    assert.deepEqual(csv, repositories.map(row => [month, ...fields.map(key => row[key])].join(",")));
    const sum = key => repositories.reduce((n, row) => n + row[key], 0);
    const article = page.split(`<article id="${month}"`)[1].split("</article>")[0];
    assert.ok(article.includes(`${sum("initialFailures").toLocaleString("en-US")} of ${sum("runs").toLocaleString("en-US")} eligible`));
    if (sum("retriedFailures"))
      assert.ok(article.includes((100 * sum("recovered") / sum("retriedFailures")).toFixed(1) + "%"));
    if (file === files[0]) {
      for (const row of repositories) assert.ok(page.includes(">" + row.repo + "</a>"));
      assert.equal(dataset.dateModified, snapshot.collectedAt.slice(0, 10));
    }
  }
});

test("report rates weight individual runs and distinguish missing observations from zero", async () => {
  const { module: { sum, percent } } = await runnerImport("./src/research/metrics.ts");
  const totals = sum([{ runs: 10, initialFailures: 10 }, { runs: 190, initialFailures: 0 }]);
  assert.equal(percent(totals.initialFailures, totals.runs), "5.0%");
  assert.equal(percent(0, 0), "N/A");
  assert.equal(percent(0, 1), "0.0%");
});
