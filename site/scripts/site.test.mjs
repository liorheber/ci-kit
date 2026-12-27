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
    "/docs/lint",
    "/docs/pr-brief",
    "/docs/ci-doctor",
    "/docs/release",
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
      if (target.pathname.startsWith("/checkout/")) {
        assert.ok(readFileSync("dist" + target.pathname).length > 0);
        continue;
      }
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
  assert.match(workflow, /actions\/pr-brief@v0\.4\.0.*actions\/lint@v0\.4\.0/s);
  assert.doesNotMatch(workflow, /@[a-f0-9]{40}|\b(base|head|ref):/);
  assert.match(downloads[1][1], /id: no-checkout-log/);
  const docs = pages
    .get("/docs")
    .replace(/<[^>]*>/g, "")
    .replaceAll("&#x27;", "'")
    .replaceAll("&quot;", '"');
  for (const [name, content] of downloads) assert.ok(docs.includes(content), name + " differs from docs");
});

test("the five demos and CI Doctor setup are linked in prerendered HTML", () => {
  const home = pages.get("/");
  assert.match(home, /href="https:\/\/github.com\/liorheber\/ci-kit" aria-label="Star us on GitHub"/);
  for (const id of ["visual-diff", "lint", "jev-lint", "pr-brief", "ci-doctor", "release"]) {
    assert.ok(home.includes(`id="${id}"`));
    assert.ok(home.includes(`id="start/${id}"`));
  }
  for (const label of ["Registry outage", "Unit test", "Go format", "Deployment", "4 of 5 previous retries passed"]) {
    assert.ok(home.includes(label), label);
  }
  const guide = pages.get("/docs/ci-doctor").replace(/<[^>]*>/g, "");
  const step = guide.indexOf("- if: failure()\n  uses: liorheber/ci-kit/actions/ci-doctor@v0.4.0");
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
  const step = "- if: failure()\n  uses: liorheber/ci-kit/actions/ci-doctor@v0.4.0";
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

test("legacy lint links serve canonical content and preserve bookmarks", () => {
  const page = pages.get("/docs/lint");
  assert.equal(html("/docs/jev-lint"), page);
  assert.equal(readFileSync("dist/docs/jev-lint.html", "utf8"), page);
  assert.doesNotMatch(sitemap, /jev-lint/);
  for (const id of [
    "flag-a-new-debug-log",
    "follow-a-finding",
    "ask-a-model-about-a-migration",
    "connect-a-provider",
    "migration",
  ])
    assert.ok(page.includes('id="' + id + '"'), id);
  for (const content of pages.values()) {
    assert.doesNotMatch(
      content,
      /octo\/checkout|file:\/\/|\/Users\/|ci-kit schema jev-lint|ci-kit jev-lint|actions\/jev-lint@/,
    );
    for (const [, ref] of content.matchAll(/liorheber\/ci-kit\/actions\/[\w-]+@([\w.-]+)/g))
      assert.equal(ref, "v0.4.0");
  }
});

test("workflows default to read-only, support trusted providers and keep permissions minimal", async () => {
  const {
    module: { workflow, tools, setupFile },
  } = await runnerImport("./src/workflows.ts");
  for (const { name } of tools) {
    const local = workflow([name]);
    assert.match(local, /fetch-depth: 0/);
    assert.match(local, /persist-credentials: false/);
    assert.match(local, /contents: read/);
    assert.doesNotMatch(local, /write|secrets\.|ai: "true"/);
    assert.ok(local.includes(name === "lint" ? 'comment: "false"' : 'github-token: ""'));
    if (name === "lint") assert.match(local, /offline: "true"/);
    if (name === "visual-diff") assert.match(local, /if: always\(\)[\s\S]*visual-results\/\*\.png/);
    const agent = setupFile("Coding agents", [name]).code;
    assert.ok(agent.includes("ci-kit schema " + name) && agent.includes("--json"));
    const writable = workflow([name], "trunk", { comments: true });
    assert.ok(writable.includes("pull-requests: write") && writable.includes("refs/remotes/origin/trunk"));
    assert.doesNotMatch(writable, /github-token: ""|comment: "false"/);
    for (const [provider, secret] of Object.entries({
      typesafe: "TYPESAFE_API_KEY",
      openai: "OPENAI_API_KEY",
      anthropic: "ANTHROPIC_API_KEY",
      vercel: "AI_GATEWAY_API_KEY",
      ...(name === "lint" ? { custom: "DECISION_API_KEY" } : {}),
    })) {
      const output = workflow([name], "", { [name]: provider });
      assert.ok(output.includes("github.event.pull_request.head.repo.full_name == github.repository"));
      assert.ok(output.includes("secrets." + secret));
      assert.doesNotMatch(output, /offline: "true"|pull-requests: write/);
      if (name === "lint") assert.ok(output.includes("provider: " + provider));
      else {
        assert.ok(output.includes("llm: " + (provider === "typesafe" ? "off" : provider)));
        assert.ok(
          output.includes("decision-provider: " + (["typesafe", "vercel"].includes(provider) ? provider : "off")),
        );
        assert.ok(output.includes(secret.toLowerCase().replaceAll("_", "-") + ":"));
      }
    }
  }
  assert.throws(() => workflow(["lint"], "main\nmalicious: text"));
});

test("checkout measurements and inspection points match the example", () => {
  const report = JSON.parse(readFileSync("src/checkout.json", "utf8"));
  const [pair] = report.results;
  assert.equal(pair.diff_pixels, 3990);
  assert.equal(pair.ignored_aa_pixels, 12);
  assert.deepEqual(
    pair.regions.map((r) => r.diff_pixels),
    [3875, 115],
  );
  assert.deepEqual(pair.regions[0].shift, { dx: 36, dy: 0 });
  assert.equal(pair.regions[1].shift, undefined);
  for (const file of [pair.base_png, pair.head_png, pair.focus_png, pair.diff_png])
    assert.ok(readFileSync("dist/checkout/" + file).length);
  for (const term of [
    "price.ts:3",
    "cart.ts:1",
    "price(20) → 20",
    "Debug log on line 2",
    "Missing test update",
    "3,990 changed pixels",
  ])
    assert.ok(pageText("/").includes(term), term);
});

test("release links cover all platforms, checksums and both installers", () => {
  const cli = pages.get("/docs/cli");
  for (const os of ["linux", "darwin", "windows"])
    for (const arch of ["amd64", "arm64"])
      assert.ok(
        cli.includes("/releases/download/v0.4.0/ci-kit_" + os + "_" + arch + (os === "windows" ? ".exe" : "") + '"'),
      );
  for (const suffix of [
    "releases/tag/v0.4.0",
    "v0.4.0/checksums.txt",
    "v0.4.0/scripts/install.sh",
    "v0.4.0/scripts/install.ps1",
  ])
    assert.ok(cli.includes(suffix), suffix);
});

test("search leads with the command guide and keeps legacy migration results", async () => {
  const {
    module: { searchDocs },
  } = await runnerImport("./src/docs.ts");
  for (const name of ["lint", "pr-brief", "visual-diff", "ci-doctor", "release"])
    assert.equal(searchDocs("ci-kit " + name)[0].doc.id, name);
  assert.ok(searchDocs("jev-lint").some((item) => item.href === "/docs/lint#migration"));
});

test("sample reports are copyable without links to a fictional repository", () => {
  for (const name of ["brief", "lint"]) {
    const sample = JSON.parse(readFileSync("src/checkout-" + name + ".json", "utf8"));
    assert.doesNotMatch(JSON.stringify(sample), /https?:|file:|\/Users\//);
    if (name === "brief") {
      const [target] = sample.brief.review_plan;
      assert.equal(target.line, 3);
      assert.equal(target.tests[0].assertion, "price(20) → 20");
      assert.equal(target.callers[0].path, "src/checkout/cart.ts");
    } else {
      assert.deepEqual(
        sample.trace.map((rule) => rule.status),
        ["matched", "matched", "skipped"],
      );
      assert.equal(sample.findings[0].line, 2);
      assert.equal(sample.decision.requests, 0);
    }
  }
});

test("the Examples disclosure links to all five demos from every page", () => {
  for (const [path, page] of pages) {
    const header = page.match(/<header\b.*?<\/header>/s)?.[0] ?? "";
    assert.match(header, /aria-expanded="false" aria-controls="example-links"/, path);
    const links = header.match(/id="example-links"[^>]*>(.*?)<\/div>/s)?.[1] ?? "";
    for (const id of ["ci-doctor", "lint", "pr-brief", "visual-diff", "release"]) {
      assert.ok(links.includes(`href="/#${id}"`), path + " " + id);
      assert.equal(header.split(`href="/#${id}"`).length, 2, path + " " + id);
    }
  }
});

test("setup renders keyless picker values before hydration", () => {
  const home = pages.get("/");
  const setup = home.slice(home.indexOf('class="action-options"'), home.indexOf('class="comment-choice"'));
  assert.equal(setup.match(/role="combobox"/g)?.length, 2);
  assert.equal(setup.match(/Local checks/g)?.length, 2);
  assert.equal(setup.match(/No key/g)?.length, 2);
  assert.doesNotMatch(home, /<(select|datalist)\b/);
});

test("release review groups exports and keeps customer notes free of private references", () => {
  const sample = JSON.parse(readFileSync("src/release-sample.json", "utf8"));
  const { changes, entries, quality } = sample;
  assert.equal(changes.length, 7);
  assert.equal(entries.length, 3);
  assert.equal(quality.ready, false);
  assert.equal(quality.blockers.length, 1);
  const auth = changes.find((change) => change.sha === quality.blockers[0].sha);
  assert.equal(auth.pr, 184);
  assert.equal(auth.evidence[0].detail, "SESSION_DAYS changed from 30 to 7");
  assert.equal(changes.find((change) => change.pr === 183).reverted_by,
    changes.find((change) => change.excluded === "revert").sha);
  assert.equal(changes.find((change) => change.excluded === "internal").pr, 186);
  const csv = entries.find((entry) => entry.section === "New");
  assert.deepEqual(csv.sources.map((sha) => changes.find((change) => change.sha === sha).pr), [181, 182]);
  assert.doesNotMatch(sample.notes, /#\d|https?:|[a-f0-9]{8}/);
  assert.match(sample.notes, /Draft · Review required/);
  assert.doesNotMatch(JSON.stringify(sample), /https?:|file:|octo\/billing/);
  const guide = pageText("/docs/release");
  for (const command of ["ci-kit schema release", "ci-kit release --pr 184", "ci-kit release --since v1.2.0 --check --json",
    "--audience customers --markdown", "quality.ready", "quality.blockers", "entries[].sources", "changes[].evidence"]) {
    assert.ok(guide.includes(command), command);
  }
  assert.ok(guide.includes("If your session expires after seven days, sign in again."));
});

test("release setup only requests read permissions across audiences and checks", async () => {
  const { module: release } = await runnerImport("./src/release.ts");
  for (const { value } of release.audiences) {
    for (const check of [false, true]) {
      const workflow = release.releaseWorkflow(value, check);
      assert.match(workflow, /permissions:\n  contents: read\n  pull-requests: read\njobs:/);
      assert.match(workflow, /fetch-depth: 0\n +persist-credentials: false/);
      assert.match(workflow, /liorheber\/ci-kit\/actions\/release@v0\.4\.0/);
      assert.ok(workflow.includes("audience: " + value));
      assert.equal(workflow.includes('check: "true"'), check);
      assert.doesNotMatch(workflow, /secrets\.|: write|draft:|labels:|memory:/);
      const instructions = release.releaseInstructions(value, check);
      assert.ok(instructions.includes(release.releaseCommand(value, check) + " --json"));
      assert.match(instructions, /quality\.ready/);
    }
  }
});
