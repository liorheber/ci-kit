import assert from "node:assert/strict";
import { mkdtemp, readFile, rm, stat } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { test } from "node:test";
import { checkSite, compare, save, summary, template } from "./track.mjs";

test("a missing observation stays unknown and differs from an observed absence", () => {
  const data = template();
  assert.equal(data.answers.length, 24);
  assert.match(summary(data), /ChatGPT .*mentions unknown/);
  Object.assign(data.answers[0], {
    mentioned: true, recommended: false, citations: ["https://www.ci-kit.com/"],
    competitors: ["Example"], accuracy: "mixed",
  });
  Object.assign(data.answers[1], { mentioned: false, citations: [] });
  data.metrics.period = "2026-11";
  data.metrics.google.clicks = 0;
  data.independentReferences = ["https://example.org/article"];
  const result = summary(data);
  assert.match(result, /mentions 1\/2 .*recommendations 0\/1 .*cited 1\/2 .*accurate 0\/1/);
  assert.match(result, /Independent references: 1/);
  assert.match(result, /clicks 0 .*impressions unknown/);
  assert.match(result, /Other tools: Example/);
  assert.match(result, /Check mixed answer/);
  data.answers[0].mentioned = "no";
  assert.throws(() => summary(data), /true, false or null/);
});

test("the public check catches redirects, mismatches and missing pages without requesting external hosts", async () => {
  const origin = "https://www.ci-kit.com";
  const paths = ["/", "/redirect", "/wrong", "/duplicate", "/unreachable"];
  const calls = [];
  const site = await checkSite(async (url, opts) => {
    assert.equal(opts.redirect, "manual");
    calls.push(url);
    if (url.endsWith(".xml"))
      return new Response(paths.map(p => "<loc>" + origin + p + "</loc>").join("") +
        "<loc>https://example.org/private</loc>");
    if (url.endsWith("/unreachable")) throw Error("timeout");
    if (url.endsWith("/redirect")) return new Response("", { status: 308 });
    const tag = '<link rel="canonical" href="' + origin + '/">';
    return new Response(url.endsWith("/duplicate") ? tag + tag : tag);
  });
  assert.deepEqual(calls, [origin + "/sitemap.xml", ...paths.map(p => origin + p)]);
  assert.deepEqual(site.pages.map(p => p.ok), [true, false, false, false, false, false]);
  assert.equal(site.pages[4].error, "timeout");
  const missing = await checkSite(async () => new Response("", { status: 404 }));
  assert.equal(missing.status, 404);
  assert.equal(missing.issues.length, 1);
});

test("new snapshots are private and cannot overwrite an earlier observation", async t => {
  const dir = await mkdtemp(join(tmpdir(), "visibility-"));
  t.after(() => rm(dir, { recursive: true, force: true }));
  const data = template();
  const file = await save(data, dir);
  assert.deepEqual(JSON.parse(await readFile(file, "utf8")), data);
  if (process.platform !== "win32") assert.equal((await stat(file)).mode & 0o077, 0);
  await assert.rejects(save(data, dir), { code: "EEXIST" });
});

test("search metrics require a calendar month and nonnegative integer counts", () => {
  const data = template();
  data.metrics.bing.clicks = 0;
  for (const period of [null, "", "2026-00", "2026-13", "2026-4", "2026-04-01", 202604]) {
    data.metrics.period = period;
    assert.throws(() => summary(data), /YYYY-MM/);
  }
  data.metrics.period = "2026-12";
  assert.match(summary(data), /Bing 2026-12 .*clicks 0/);
  for (const count of [-1, 0.5, "10", false, Number.MAX_SAFE_INTEGER + 1]) {
    data.metrics.google.impressions = count;
    assert.throws(() => summary(data), /nonnegative integer/);
  }
});

test("owned links can be citations but cannot count as independent coverage", () => {
  const data = template();
  for (const url of ["https://ci-kit.com", "https://www.ci-kit.com/learn", "https://liorheber.com/",
    "https://github.com/LiorHeber/CI-Kit/issues/2", "https://raw.githubusercontent.com/liorheber/ci-kit/main/README.md"]) {
    data.answers[0].citations = [url];
    data.independentReferences = [url];
    assert.throws(() => summary(data), /Project-owned/);
  }
  const thirdParty = "https://github.com/other/ci-kit";
  data.independentReferences = [thirdParty, thirdParty + "#section"];
  assert.match(summary(data), /Independent references: 1/);
  data.independentReferences = ["https://user@example.org"];
  assert.throws(() => summary(data), /without credentials/);
});

test("recommendations and accuracy labels require a recorded mention", () => {
  const data = template();
  const answer = data.answers[0];
  answer.recommended = true;
  assert.throws(() => summary(data), /mentioned=true/);
  answer.mentioned = false;
  assert.throws(() => summary(data), /mentioned=true/);
  answer.recommended = false;
  answer.accuracy = "accurate";
  assert.throws(() => summary(data), /mentioned=true/);
});

test("changes compare only matched engine, question and field, even if rows were reordered", () => {
  const current = template(), previous = template();
  Object.assign(previous.answers[0], { mentioned: true, citations: ["https://www.ci-kit.com"] });
  Object.assign(current.answers[0], { mentioned: false, citations: [] });
  previous.answers[1].mentioned = true;
  current.answers[2].mentioned = true;
  previous.answers[6].mentioned = false;
  current.answers[6].mentioned = true;
  previous.answers.reverse();
  const result = compare(current, previous);
  assert.match(result, /ChatGPT .*mentions -1 of 1 .*recommendations unknown .*cited -1 of 1/);
  assert.match(result, /Claude .*mentions \+1 of 1/);
  assert.match(result, /Perplexity .*mentions unknown/);
});
