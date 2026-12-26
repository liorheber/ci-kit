import { strFromU8, unzipSync } from "fflate";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { test } from "node:test";

const html = (path) => readFileSync("dist" + path + "/index.html", "utf8");
const sitemap = readFileSync("dist/sitemap.xml", "utf8");
const pages = new Map(
  Array.from(sitemap.matchAll(/<loc>([^<]+)<\/loc>/g), ([, url]) => {
    const { pathname } = new URL(url);
    return [pathname, html(pathname)];
  }),
);

test("each guide is available at its own URL with no client rendering required", () => {
  for (const path of [
    "/docs",
    "/docs/visual-diff",
    "/docs/jev-lint",
    "/docs/pr-brief",
    "/docs/ci-doctor",
    "/docs/configuration",
    "/docs/cli",
    "/docs/agents",
  ]) {
    const page = pages.get(path);
    assert.ok(page, path);
    assert.match(page, /<article>.*?<h1>[^<]+<\/h1>/s);
    assert.ok(page.includes('rel="canonical" href="https://ci-kit.com' + path + '"'));
    assert.equal(readFileSync("dist" + path + ".html", "utf8"), page);
  }
});

test("all internal links and fragments resolve in the exported pages", () => {
  for (const [path, page] of pages) {
    for (const [, href] of page.matchAll(/<a\s[^>]*?href="([/#][^"]*)"/g)) {
      const target = new URL(href, "https://ci-kit.com" + path);
      const destination = pages.get(target.pathname);
      assert.ok(destination, path + " links to missing " + href);
      if (target.hash)
        assert.ok(destination.includes('id="' + target.hash.slice(1) + '"'), path + " links to missing " + href);
    }
  }
});

test("the default ZIP contents match the documented two-file setup", () => {
  const home = pages.get("/");
  assert.match(home, /href="\/docs"/);
  assert.doesNotMatch(home, /go install /);
  const [, data] = home.match(/href="data:application\/zip;base64,([^"]+)" download="ci-kit-setup.zip"/);
  const files = unzipSync(Buffer.from(data, "base64"));
  const downloads = Object.entries(files).map(([name, bytes]) => [name, strFromU8(bytes).trim()]);
  assert.deepEqual(
    downloads.map(([name]) => name),
    [".github/workflows/ci-kit.yml", ".ci-kit.yml"],
  );
  const workflow = downloads[0][1];
  assert.match(workflow, /actions\/pr-brief@main.*actions\/jev-lint@main/s);
  assert.doesNotMatch(workflow, /@[a-f0-9]{40}|\b(base|head|ref):/);
  assert.match(downloads[1][1], /id: no-debug-log/);
  const docs = pages
    .get("/docs")
    .replace(/<[^>]*>/g, "")
    .replaceAll("&#x27;", "'")
    .replaceAll("&quot;", '"');
  for (const [name, content] of downloads) assert.ok(docs.includes(content), name + " differs from docs");
});

test("the four demos and CI doctor setup are linked in prerendered HTML", () => {
  const home = pages.get("/");
  assert.match(home, /href="https:\/\/github.com\/liorheber\/ci-kit" aria-label="Star us on GitHub"/);
  for (const id of ["visual-diff", "jev-lint", "pr-brief", "ci-doctor"]) {
    assert.ok(home.includes(`id="${id}"`));
    assert.ok(home.includes(`id="start/${id}"`));
  }
  for (const label of ["Registry outage", "Unit test", "Go format", "Deployment", "4 of 5 previous retries passed"]) {
    assert.ok(home.includes(label), label);
  }
  const guide = pages.get("/docs/ci-doctor").replace(/<[^>]*>/g, "");
  const step = guide.indexOf("- if: failure()\n  uses: liorheber/ci-kit/actions/ci-doctor@main");
  assert.ok(step > 0);
  assert.ok(guide.indexOf("ci-kit init --ci-doctor --remember") > step);
  assert.match(guide, /Inline mode is read-only/);
  assert.match(guide, /ci-doctor-history/);
  assert.match(guide, /Automatic edits cover Go formatting only/);
});
