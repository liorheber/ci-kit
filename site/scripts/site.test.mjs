import { runnerImport } from "vite";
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

test("the four demos and CI Doctor setup are linked in prerendered HTML", () => {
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

function pageText(url) {
  return pages
    .get(url)
    .replace(/<[^>]*>/g, "")
    .replaceAll("&#x27;", "'")
    .replaceAll("&quot;", '"');
}

test("CI Doctor's five investigations include both recovery paths and cases that need review", async () => {
  const {
    module: { cases },
  } = await runnerImport("./src/components/doctor-cases.ts");
  const home = pages.get("/");
  assert.deepEqual(Object.fromEntries(cases.map((c) => [c.id, c.decision])), {
    registry: "rerun",
    test: "fix",
    format: "fix",
    deploy: "review",
    recurring: "review",
  });
  for (const sample of cases) {
    assert.ok(home.includes(sample.label), sample.label);
    if (sample.decision === "rerun") assert.ok(sample.retry >= 80 && sample.fix <= 20);
    if (sample.decision === "fix") assert.ok(sample.fix >= 80 && sample.retry <= 20);
  }
  for (const stage of [
    "Failed job",
    "Log evidence",
    "Repository memory",
    "LLM diagnosis",
    "Jev scores",
    "Recommendation",
    "Outcome",
  ]) {
    assert.ok(home.includes('title="' + stage + '"'), stage);
  }
  for (const detail of ["AI-assisted", "Local rules", "96%", "4%", "4 of 5 previous retries passed"])
    assert.ok(pageText("/").includes(detail), detail);
});

test("provider examples use secret references and only enable supported roles", async () => {
  const { module: d } = await runnerImport("./src/doctor.ts");
  const step = "- if: failure()\n  uses: liorheber/ci-kit/actions/ci-doctor@main";
  assert.equal(d.DOCTOR_INLINE, step);
  for (const [key, secret] of Object.entries({
    vercel: "AI_GATEWAY_API_KEY",
    openai: "OPENAI_API_KEY",
    anthropic: "ANTHROPIC_API_KEY",
    typesafe: "TYPESAFE_API_KEY",
  })) {
    const input = secret.toLowerCase().replaceAll("_", "-");
    assert.equal(
      d.doctorInline(key),
      step + "\n  with:\n    ai: 'true'\n    " + input + ": ${{ secrets." + secret + " }}\n    memory: read",
    );
    const cmd = d.doctorInvestigation(key).split(" \\\n  ").join(" ");
    assert.ok(cmd.startsWith("ci-kit ci-doctor --repo OWNER/REPO --run 123 --ai --history "));
    assert.ok(cmd.endsWith("--json"));
    if (key === "typesafe") {
      assert.ok(cmd.includes("--llm off --jev typesafe"));
      assert.ok(!cmd.includes("--source"));
    } else {
      assert.ok(cmd.includes("--source"));
      if (key !== "vercel") assert.ok(cmd.includes("--llm " + key + " --jev off"));
    }
  }
  assert.equal(d.DOCTOR_AI_WATCHDOG, "ci-kit init --ci-doctor --ai --remember --retention-days 90");
  const guide = pageText("/docs/ci-doctor");
  for (const command of [d.DOCTOR_AI, d.DOCTOR_AI_WATCHDOG]) assert.ok(guide.includes(command), command);
  assert.ok(pageText("/docs/cli").includes(d.DOCTOR_INVESTIGATE));
});

test("the guides distinguish previewing, recording and acting on CI history", () => {
  const guide = pageText("/docs/ci-doctor");
  for (const term of [
    "--ai",
    "--llm",
    "--jev",
    "--model",
    "--jev-model",
    "--source",
    "--history",
    "--remember",
    "--note",
    "--retention-days",
    "--apply",
    "--fix-branch",
    "100 failed steps",
    "history.json",
    "memory.expiring",
    "--history --retention-days 90 --json",
    "--history --retention-days 90 --remember --json",
  ]) {
    assert.ok(guide.includes(term), term);
  }
  const agents = pageText("/docs/agents");
  assert.ok(agents.includes("analysis.diagnosis") && agents.includes("analysis.scores"));
});
