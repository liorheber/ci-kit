import assert from "node:assert/strict";
import { readdirSync, readFileSync } from "node:fs";
import test from "node:test";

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
  }
  for (const file of files.filter(name => name.endsWith(".css")))
    for (const [, url] of read(file).matchAll(/(?:url\(|@import )["']?([^"')\s]+)/g)) assert.ok(own(url) || url.startsWith("data:"), file + " loads " + url);
});

test("the site stores only the animation choice, for the current tab", () => {
  const scripts = files.filter(name => name.endsWith(".js"));
  assert.ok(scripts.length > 0);
  const bundle = scripts.map(read).join("\n");
  assert.doesNotMatch(bundle, /document\.cookie|localStorage|indexedDB\.open|sendBeacon|serviceWorker\.register/);
  assert.deepEqual([...bundle.matchAll(/sessionStorage\.setItem\(([^,]+),/g)].map(match => match[1].slice(1, -1)), ["motion"]);
});
