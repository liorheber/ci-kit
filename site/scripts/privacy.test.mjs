import assert from "node:assert/strict";
import { readdirSync, readFileSync } from "node:fs";
import test from "node:test";
import { chromium } from "playwright-core";
import { preview } from "vite";

const files = readdirSync("dist", { recursive: true });
const read = (file) => readFileSync("dist/" + file, "utf8");
const own = (url) => new URL(url, "https://www.ci-kit.com/").origin === "https://www.ci-kit.com";

test("pages load scripts, styles, fonts and images only from ci-kit.com", () => {
  for (const file of files.filter(name => name.endsWith(".html") && !name.startsWith("google"))) {
    const html = read(file);
    for (const [tag] of html.matchAll(/<(?:script|img|iframe|source|video|audio|embed|link)\s[^>]*>/g)) {
      if (/rel="(?:canonical|alternate|help)"/.test(tag)) continue;
      for (const [, url] of tag.matchAll(/\s(?:src|href)="([^"]+)"/g)) assert.ok(own(url), file + " loads " + url);
    }
    assert.ok(html.includes('href="/privacy"'), file + " has no privacy link");
    assert.match(html, />Cookie settings<\/button>/, file);
    assert.doesNotMatch(html, /_vercel\/insights|va.vercel-scripts.com/, file);
  }
  for (const file of files.filter(name => name.endsWith(".css")))
    for (const [, url] of read(file).matchAll(/(?:url\(|@import )["']?([^"')\s]+)/g)) assert.ok(own(url) || url.startsWith("data:"), file + " loads " + url);
});

test("the site stores only the tab’s motion setting and the analytics choice", () => {
  const scripts = files.filter(name => name.endsWith(".js"));
  assert.ok(scripts.length > 0);
  const bundle = scripts.map(read).join("\n");
  assert.doesNotMatch(bundle, /document\.cookie|indexedDB\.open|sendBeacon|serviceWorker\.register/);
  assert.match(bundle, /"ci-kit\.analytics\.v1"/);
  assert.equal(bundle.match(/localStorage\.setItem/g)?.length, 1);
  assert.deepEqual([...bundle.matchAll(/sessionStorage\.setItem\(([^,]+),/g)].map(match => match[1].slice(1, -1)), ["motion"]);
});

test("analytics requires opt-in and stops in already-loaded tabs on withdrawal", async t => {
  const browser = await chromium.launch({ channel: "chrome" }).catch(error => {
    if (!/distribution 'chrome' is not found/.test(error.message)) throw error;
    t.skip("Install Chrome to run the analytics consent test");
  });
  if (!browser) return;
  t.after(() => browser.close());
  const server = await preview({ preview: { host: "127.0.0.1", port: 0, open: false } });
  t.after(() => server.close());
  const origin = new URL(server.resolvedUrls.local[0]).origin;
  const context = await browser.newContext({ baseURL: origin, reducedMotion: "reduce" });
  context.setDefaultTimeout(5000);

  // Keep the real React SDK. Stand in for the remote script and retain its
  // original callback even when React unmounts Analytics.
  const requests = [];
  await context.route("**/*", route => {
    const { origin: host, pathname } = new URL(route.request().url());
    if (host !== origin) return route.abort();
    if (!pathname.startsWith("/_vercel/insights/")) return route.continue();
    requests.push(pathname);
    return route.fulfill({
      contentType: "application/javascript",
      body: 'window.filterEvent = window.vaq.find(([name]) => name === "beforeSend")[1]',
    });
  });
  const page = await context.newPage();
  const button = name => page.getByRole("button", { name, exact: true });
  const send = tab => tab.evaluate(() => window.filterEvent({ type: "pageview", url: location.href }));
  await page.goto("/");
  await button("Decline").waitFor();
  assert.equal(await page.getByRole("link", { name: "Privacy details" }).getAttribute("href"), "/privacy#optional-analytics");
  assert.match(read("privacy.html"), /id="optional-analytics"/);
  const appearance = locator => locator.evaluate(element => {
    const { color, backgroundColor, font, width, height } = getComputedStyle(element);
    return { color, backgroundColor, font, width, height };
  });
  assert.deepEqual(await appearance(button("Decline")), await appearance(button("Allow")));
  assert.deepEqual(requests, []);
  await button("Close cookie settings").click();
  assert.equal(await page.evaluate(() => localStorage.length), 0);
  await button("Cookie settings").click();
  await button("Decline").click();
  await page.goto("/privacy?search=test#optional-analytics");
  await button("Cookie settings").click();
  await page.getByText("Analytics is off", { exact: true }).waitFor();
  assert.deepEqual(requests, []);

  await button("Allow").click();
  await page.waitForFunction(() => window.filterEvent !== undefined);
  assert.deepEqual(await send(page), { type: "pageview", url: origin + "/privacy" });
  const other = await context.newPage();
  await other.goto("/docs");
  await other.waitForFunction(() => window.filterEvent !== undefined);
  assert.equal((await send(other)).url, origin + "/docs");
  await button("Cookie settings").click();
  await page.getByText("Analytics is on", { exact: true }).waitFor();
  await button("Allow").press("Escape");
  assert.ok(await button("Allow").isHidden());
  assert.ok(await send(page));
  await button("Cookie settings").click();
  await button("Decline").click();
  assert.equal(await send(page), null);
  assert.equal(await send(other), null);
  await page.reload();
  await button("Cookie settings").click();
  await page.getByText("Analytics is off", { exact: true }).waitFor();
  assert.deepEqual(requests, Array(2).fill("/_vercel/insights/script.js"));

  await other.close();
  for (const value of ["invalid", JSON.stringify({ choice: "allow", time: Date.now() - 180 * 86400000 })]) {
    await page.evaluate(value => localStorage.setItem("ci-kit.analytics.v1", value), value);
    await page.reload();
    await button("Allow").waitFor();
  }
  await page.addInitScript(() => {
    Object.defineProperty(window, "localStorage", { get() { throw new Error("blocked"); } });
  });
  await page.reload();
  await button("Allow").click();
  await page.getByRole("alert").waitFor();
  assert.equal(requests.length, 2);
});
