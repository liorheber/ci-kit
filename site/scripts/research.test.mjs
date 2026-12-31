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
    assert.match(article, /<button [^>]*aria-label="Copy citation"/);
    assert.ok(article.includes(`${sum("initialFailures").toLocaleString("en-US")} of ${sum("runs").toLocaleString("en-US")} eligible`));
    if (sum("retriedFailures")) {
      const rate = (100 * sum("recovered") / sum("retriedFailures")).toFixed(1);
      assert.ok(article.includes(`Of the ${sum("retriedFailures").toLocaleString("en-US")} retried failures, ${sum("recovered").toLocaleString("en-US")} passed on their latest attempt (${rate}%)`));
    }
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

test("the report renders its picker, outcome controls and proportional meters before hydration", () => {
  const html = readFileSync("dist/data/index.html", "utf8");
  const section = html.split('<section id="repositories"')[1].split("</section>")[0];
  assert.match(section, /Report month<\/div><button [^>]*role="combobox"/);
  assert.match(section, /role="group" aria-label="Compare outcomes"/);
  assert.deepEqual([...section.matchAll(/aria-pressed="(true|false)"/g)].map(m => m[1]), ["true", "false", "false"]);

  const rows = section.split('<tr>').slice(2);
  const file = readdirSync("src/research/snapshots").filter(name => name.endsWith(".json")).sort().at(-1);
  const { repositories } = JSON.parse(readFileSync("src/research/snapshots/" + file));
  assert.equal(rows.length, repositories.length);
  for (const row of rows) {
    const { initialFailures, runs } = repositories.find(({ repo }) => row.includes(">" + repo + "</a>"));
    const meter = row.match(/class="report-bar" aria-hidden="true"([^>]*)><span style="width:([\d.]+)%"/);
    assert.equal(meter[1].includes("data-unavailable"), runs === 0);
    assert.equal(Number(meter[2]), runs ? (initialFailures / runs) * 100 : 0);
  }
});

test("a shared report leads from the sample to CI Doctor and its read-only setup", () => {
  const page = readFileSync("dist/data/index.html", "utf8");
  const card = "https://www.ci-kit.com/share/actions-data.jpg";
  assert.ok(page.includes(`property="og:image" content="${card}"`));
  assert.ok(page.includes(`name="twitter:image" content="${card}"`));
  assert.ok(readFileSync("dist/share/actions-data.jpg").length > 0);

  const outcomes = page.split('<section id="outcomes">')[1].split("</section>")[0];
  const history = page.split('<section id="history">')[1].split("</section>")[0];
  assert.ok(outcomes.includes('aria-label="Copy citation"'));
  for (const section of [outcomes, history])
    assert.ok(section.includes('href="/examples/ci-doctor"'));

  const demo = readFileSync("dist/examples/ci-doctor/index.html", "utf8");
  assert.match(demo, /503 Service Unavailable/);
  assert.ok(demo.includes('href="/#start/ci-doctor"'));
  assert.ok(history.includes('href="/docs/ci-doctor#diagnose-one-job"'));
  assert.ok(readFileSync("dist/docs/ci-doctor/index.html", "utf8").includes('id="diagnose-one-job"'));
});
