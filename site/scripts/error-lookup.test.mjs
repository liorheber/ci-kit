import assert from "node:assert/strict";
import test from "node:test";
import { chromium } from "playwright-core";
import { preview, runnerImport } from "vite";

test("match specific errors, preserve simultaneous signals and avoid guessing on exit codes", async () => {
  const { module: { lookup, problems } } = await runnerImport("./src/learn/errorGuide.ts");
  for (const problem of problems) assert.deepEqual(lookup(problem.example), [problem]);
  for (const text of ["", "   ", "Process completed with exit code 1.", "OK: 503 tests passed", "Warning: unknown failure"]) {
    assert.deepEqual(lookup(text), []);
  }
  assert.equal(lookup("disk space")[0].label, "Disk space");
  assert.equal(lookup("fatal: ambiguous argument 'HEAD^'")[0].label, "Git history");
  assert.equal(lookup("error TS2322: type mismatch")[0].label, "Build error");
  assert.deepEqual(lookup("npm ERR! code E503\n--- FAIL: TestSum").map(p => p.label), ["npm E503", "Test failure"]);
});

test("local lookup works offline, clears excerpts and fits narrow screens", async t => {
  const browser = await chromium.launch({ channel: "chrome" }).catch(error => {
    if (!/distribution 'chrome' is not found/.test(error.message)) throw error;
    t.skip("Install Chrome to run the offline lookup test");
  });
  if (!browser) return;
  t.after(() => browser.close());
  const server = await preview({ preview: { host: "127.0.0.1", port: 0, open: false } });
  t.after(() => server.close());
  const url = new URL("/learn/diagnose-github-actions#error-lookup", server.resolvedUrls.local[0]).href;
  const page = await browser.newPage({ reducedMotion: "reduce" });
  page.setDefaultTimeout(5000);
  await page.goto(url, { waitUntil: "networkidle" });
  await page.getByRole("button", { name: "Decline", exact: true }).click();
  const requests = [];
  page.on("request", request => requests.push(request.resourceType()));
  await page.context().setOffline(true);
  const input = page.getByLabel("Find a GitHub Actions error");
  const box = page.locator("#error-lookup");
  const text = "anonymized-fixture-7124";
  for (const width of [375, 1280]) {
    await page.setViewportSize({ width, height: 900 });
    await box.getByRole("button", { name: "npm E503" }).click();
    await box.getByText("A service was unavailable").waitFor();
    await input.fill("fatal: bad object " + text);
    await box.getByText("Check the commit and fetch depth").waitFor();
    assert.equal(await box.evaluate(e => e.scrollWidth <= e.clientWidth), true);
    assert.equal(page.url(), url);
    assert.equal(await page.evaluate(t => [localStorage, sessionStorage].some(s => JSON.stringify(s).includes(t)), text), false);
    await input.fill("Process completed with exit code 1.");
    await box.getByText(/No matching entry/).waitFor();
    await box.getByRole("button", { name: "Clear" }).click();
    assert.equal(await input.inputValue(), "");
    assert.equal(await box.getByRole("status").innerText(), "");
  }
  assert.deepEqual(requests, []);
});
