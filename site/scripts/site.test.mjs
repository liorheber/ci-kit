import { parse } from "yaml";
import { Lexer, Parser, Evaluator, data } from "@actions/expressions";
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
    "/docs/prove",
    "/docs/test-check",
    "/docs/license",
    "/docs/ci-doctor",
    "/docs/release",
    "/docs/configuration",
    "/docs/cli",
    "/docs/agents",
  ]) {
    const page = pages.get(path);
    assert.ok(page, path);
    assert.match(page, /<article>.*?<h1>[^<]+<\/h1>/s);
    assert.ok(page.includes('rel="canonical" href="https://www.ci-kit.com' + path + '"'));
    assert.equal(readFileSync("dist" + path + ".html", "utf8"), page);
  }
});

test("all internal links and fragments resolve in the exported pages", () => {
  for (const [path, page] of pages) {
    for (const [, href] of page.matchAll(/<a\s[^>]*?href="([/#][^"]*)"/g)) {
      const target = new URL(href, "https://www.ci-kit.com" + path);
      if (target.pathname.startsWith("/checkout/") || target.pathname.startsWith("/reports/")) {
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

const actionPin = "ec757e3013c980c03b354856224e66eaa3993a01";
const template = (ai) => readFileSync("../internal/initcmd/templates/ci-kit" + (ai ? "-ai" : "") + ".yml", "utf8");

function checkZip(url, expected, path = ".github/workflows/ci-kit.yml") {
  const files = unzipSync(Buffer.from(url.split(",")[1], "base64"));
  assert.deepEqual(Object.keys(files), [path]);
  assert.equal(strFromU8(Object.values(files)[0]), expected);
}

test("both one-file workflows match the merged templates, ZIP and prerendered examples byte for byte", async () => {
  const { module: { workflow, defaults } } = await runnerImport("./src/workflows.ts");
  const { module: { archiveUrl } } = await runnerImport("./src/setupArchive.ts");
  const home = pages.get("/");
  assert.match(home, /Copy one workflow\. Open a pull request\./);
  assert.match(home, /Copy workflow/);
  const [, url] = home.match(/href="(data:application\/zip;base64,[^"]+)" download="ci-kit-setup.zip"/);
  checkZip(url, template(false));
  for (const ai of [false, true]) {
    const expected = template(ai);
    assert.equal(readFileSync("src/templates/ci-kit" + (ai ? "-ai" : "") + ".yml", "utf8"), expected);
    const generated = workflow(defaults, "", { ai });
    assert.equal(generated, expected);
    checkZip(archiveUrl(generated), expected);
    assert.ok(pageText("/docs").includes(expected));
    if (!ai) assert.ok(pageText("/").includes(expected));
    const { jobs, permissions, on } = parse(expected);
    assert.equal(on, "pull_request");
    assert.deepEqual(permissions, { actions: "read", contents: "read", "pull-requests": "write" });
    const [checkout, brief, policy, lint] = jobs.review.steps;
    assert.match(checkout.uses, /^actions\/checkout@[a-f0-9]{40}$/);
    assert.deepEqual(checkout.with, { "fetch-depth": 0, "persist-credentials": false });
    assert.equal(brief.uses, "liorheber/ci-kit/actions/pr-brief@" + actionPin);
    assert.equal(lint.uses, "liorheber/ci-kit/actions/lint@" + actionPin);
    assert.equal(brief.with.version, "v0.6.1");
    assert.equal(lint.with.version, "v0.6.1");
    assert.match(policy.run, /security, ci-workflows, go, typescript, migrations/);
    assert.doesNotMatch(generated, /provider: auto|pull_request_target|--remember|--draft|--fix/);
    if (!ai) assert.doesNotMatch(generated, /secrets\./);
  }
});

test("the eight demos and CI Doctor setup are linked in prerendered HTML", () => {
  const home = pages.get("/");
  assert.match(home, /href="https:\/\/github.com\/liorheber\/ci-kit" aria-label="Star us on GitHub"/);
  for (const id of ["visual-diff", "lint", "jev-lint", "pr-brief", "ci-doctor", "prove", "test-check", "license", "release"]) {
    assert.ok(home.includes(`id="${id}"`));
    assert.ok(home.includes(`id="start/${id}"`));
  }
  for (const label of ["Registry outage", "Unit test", "Go format", "Deployment", "4 of 5 retries passed"]) {
    assert.ok(home.includes(label), label);
  }
  const guide = pages.get("/docs/ci-doctor").replace(/<[^>]*>/g, "");
  const step = guide.indexOf("- if: failure()\n  uses: liorheber/ci-kit/actions/ci-doctor@v0.6.1");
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
    .replaceAll("&quot;", '"')
    .replaceAll("&gt;", ">")
    .replaceAll("&lt;", "<")
    .replaceAll("&amp;", "&");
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
  for (const detail of ["AI-assisted", "Local rules", "96%", "4%", "4 of 5 retries passed"])
    assert.ok(pageText("/").includes(detail), detail);
});

test("provider examples use secret references and only enable supported roles", async () => {
  const { module: d } = await runnerImport("./src/doctor.ts");
  const step = "- if: failure()\n  uses: liorheber/ci-kit/actions/ci-doctor@v0.6.1";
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
    for (const [, action, ref] of content.matchAll(/liorheber\/ci-kit\/actions\/([\w-]+)@([\w.-]+)/g))
      assert.ok(action === "test-check" ? ref === "v0.6.1" : action === "license" || action === "prove" ? ref === actionPin : ref === "v0.6.1" || ref === actionPin, ref);
  }
});

// Evaluate the expressions from the actual exported steps with synthetic event
// contexts. Never read credentials or execute workflow shell code in site tests.
function eventContext({ fork = false, actor = "author", author = "author", secrets = {} } = {}) {
  const github = {
    actor, token: "job-token", repository: "owner/project",
    event: { pull_request: {
      user: { login: author },
      head: { repo: { full_name: fork ? "fork/project" : "owner/project" } },
    } },
  };
  const context = { github, secrets, env: {} };
  function evaluate(value) {
    if (!value.startsWith("${{")) return value;
    const tokens = new Lexer(value.slice(3, -2)).lex().tokens;
    const expr = new Parser(tokens, Object.keys(context), []).parse();
    return new Evaluator(expr, JSON.parse(JSON.stringify(context), data.reviver)).evaluate().coerceString();
  }
  return { context, evaluate };
}

function inputs(yaml, event) {
  const { review } = parse(yaml).jobs;
  const { context, evaluate } = eventContext(event);
  assert.equal(review.if, undefined);
  context.env.TRUSTED = evaluate(review.env.TRUSTED);
  const [, brief, , lint] = review.steps;
  for (const step of [brief, lint]) {
    assert.equal(step.if, undefined);
    for (const [key, value] of Object.entries(step.with)) {
      if (/key$|token$/.test(key) || ["offline", "comment", "provider", "ai"].includes(key)) {
        step.with[key] = evaluate(value);
      }
    }
  }
  return { brief: brief.with, lint: lint.with };
}

test("fork and Dependabot reviews still run locally without writes or keys", async () => {
  const { module: { workflow, defaults } } = await runnerImport("./src/workflows.ts");
  const bot = "dependabot[bot]";
  const secrets = { OPENAI_API_KEY: "sample", AI_GATEWAY_API_KEY: "sample", TYPESAFE_API_KEY: "sample", ANTHROPIC_API_KEY: "sample" };
  for (const options of [{}, { ai: true }, { ai: true, lint: "openai", "pr-brief": "vercel" }]) {
    for (const event of [{ fork: true }, { author: bot }, { actor: bot }]) {
      const { brief, lint } = inputs(workflow(defaults, "", options), { ...event, secrets });
      assert.equal(brief["github-token"], "");
      assert.equal(brief.ai ?? "false", "false");
      assert.equal(lint.comment, "false");
      assert.equal(lint.offline, "true");
      assert.doesNotMatch(JSON.stringify([brief, lint]), /sample|job-token/);
    }
  }
});

test("trusted automatic workflow skips missing keys and binds the first available lint provider", async () => {
  const { module: { workflow, defaults } } = await runnerImport("./src/workflows.ts");
  const yaml = workflow(defaults, "", { ai: true });
  const { brief, lint } = inputs(yaml);
  assert.equal(brief["github-token"], "job-token");
  assert.equal(lint.comment, "true");
  assert.equal(lint.offline, "true");
  assert.equal(lint["api-key"], "");
  assert.equal(lint.provider, "");
  for (const name of ["openai", "anthropic", "typesafe", "ai-gateway"]) assert.equal(brief[name + "-api-key"], "");
  const secrets = {};
  for (const [key, provider] of [
    ["ANTHROPIC_API_KEY", "anthropic"], ["OPENAI_API_KEY", "openai"], ["JEV_API_KEY", "typesafe"],
    ["TYPESAFE_API_KEY", "typesafe"], ["AI_GATEWAY_API_KEY", "vercel"],
  ]) {
    secrets[key] = "test-" + key;
    const review = inputs(yaml, { secrets });
    assert.equal(review.lint.offline, "false");
    assert.equal(review.lint.provider, provider);
    assert.equal(review.lint["api-key"], secrets[key]);
    assert.equal(review.brief["typesafe-api-key"], secrets.TYPESAFE_API_KEY ?? secrets.JEV_API_KEY ?? "");
  }
});

test("custom read-only mode removes writes and isolates project builds from credentials", async () => {
  const { module: { workflow, tools, setupFile } } = await runnerImport("./src/workflows.ts");
  for (const { name } of tools) {
    const local = workflow([name], "", { comments: false });
    assert.doesNotMatch(local, /write|secrets\.|github\.token/);
    assert.ok(local.includes(name === "lint" ? 'comment: "false"' : 'github-token: ""'));
    const agent = setupFile("Coding agents", [name]).code;
    assert.ok(agent.includes("ci-kit schema " + name) && agent.includes("--json"));
    for (const [provider, secret] of Object.entries({
      typesafe: "TYPESAFE_API_KEY", openai: "OPENAI_API_KEY", anthropic: "ANTHROPIC_API_KEY",
      vercel: "AI_GATEWAY_API_KEY", ...(name === "lint" ? { custom: "DECISION_API_KEY" } : {}),
    })) {
      const options = { [name]: provider, comments: false };
      assert.doesNotMatch(workflow([name], "", options), /secrets\./);
      const output = workflow([name], "release/next", { ...options, ai: true });
      assert.ok(output.includes("refs/remotes/origin/release/next"));
      assert.ok(output.includes("secrets." + secret));
      assert.doesNotMatch(output, /pull-requests: write|github\.token|provider: auto/);
      const jobs = parse(output).jobs;
      if (name === "visual-diff") {
        assert.deepEqual(jobs.storybook.permissions, { contents: "read" });
        assert.doesNotMatch(JSON.stringify(jobs.storybook), /secrets\.|github\.token/);
        assert.equal(jobs.screenshots.needs, "storybook");
        assert.doesNotMatch(JSON.stringify(jobs.screenshots), /npm /);
        assert.match(output, /if: always\(\)[\s\S]*visual-results\/\*\.png/);
      }
      const step = (jobs.review ?? jobs.screenshots).steps.find((s) => s.uses?.includes("/" + name + "@"));
      if (name === "lint") assert.equal(step.with.provider, provider);
      else {
        assert.equal(step.with.llm, provider === "typesafe" ? "off" : provider);
        assert.equal(step.with["decision-provider"], ["typesafe", "vercel"].includes(provider) ? provider : "off");
      }
    }
  }
  for (const ai of [false, true]) {
    const yaml = workflow(["pr-brief", "lint"], "", { ai, comments: false });
    assert.deepEqual(parse(yaml).permissions, { contents: "read" });
    const { lint, brief } = inputs(yaml, { secrets: { OPENAI_API_KEY: "sample" } });
    assert.equal(lint.comment, "false");
    assert.equal(brief["github-token"], "");
  }
  for (const branch of ["main\nmalicious: text", "refs/heads/main", "origin/main", "HEAD", "a..b", "a;echo", "foo.lock"])
    assert.throws(() => workflow(["lint"], branch));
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
        cli.includes("/releases/download/v0.6.1/ci-kit_" + os + "_" + arch + (os === "windows" ? ".exe" : "") + '"'),
      );
  for (const suffix of [
    "releases/tag/v0.6.1",
    "v0.6.1/checksums.txt",
    "v0.6.1/scripts/install.sh",
    "v0.6.1/scripts/install.ps1",
  ])
    assert.ok(cli.includes(suffix), suffix);
});

test("search leads with the command guide and keeps legacy migration results", async () => {
  const {
    module: { searchDocs },
  } = await runnerImport("./src/docs.ts");
  for (const name of ["lint", "pr-brief", "visual-diff", "ci-doctor", "prove", "test-check", "license", "release"])
    assert.equal(searchDocs("ci-kit " + name)[0].doc.id, name);
  assert.ok(searchDocs("jev-lint").some((item) => item.href === "/docs/lint#migration"));
});

test("Prove downloads an isolated, pinned job with discovery off by default", async () => {
  const { module: { proveWorkflow, proveCommands } } = await runnerImport("./src/prove.ts");
  const { module: { archiveUrl, provePath } } = await runnerImport("./src/setupArchive.ts");
  const example = readFileSync("../actions/prove/README.md", "utf8").split("```yaml\n")[1].split("```")[0];
  assert.equal(proveWorkflow(), example);
  assert.ok(pageText("/docs/prove").includes(example.trim()));
  assert.match(proveCommands.preview.code, /--dry-run/);
  assert.match(proveCommands.gate.code, /--gate .ci\/prove.jsonl --recorded-only/);
  for (const discover of [false, true]) {
    const yaml = proveWorkflow(discover);
    checkZip(archiveUrl(yaml, undefined, provePath), yaml, ".github/workflows/prove.yml");
    const { on, permissions, jobs: { prove } } = parse(yaml);
    assert.equal(on, "pull_request");
    assert.deepEqual(permissions, { contents: "read" });
    assert.deepEqual(prove["runs-on"], ["self-hosted", "ephemeral-prove"]);
    const [checkout, action] = prove.steps;
    assert.match(checkout.uses, /^actions\/checkout@[0-9a-f]{40}$/);
    assert.deepEqual(checkout.with, { "fetch-depth": 0, "persist-credentials": false });
    assert.equal(action.uses, "liorheber/ci-kit/actions/prove@" + actionPin);
    assert.deepEqual(action.with, {
      image: "${{ vars.PROVE_RUNTIME_ID }}", gate: ".ci/prove.jsonl", version: "v0.6.1",
      ...(discover && { discover: "true" }),
    });
    const bot = "dependabot[bot]";
    for (const event of [{}, { fork: true }, { actor: bot }, { author: bot }]) {
      const { evaluate } = eventContext(event);
      assert.equal(evaluate("${{ " + prove.if + " }}"), Object.keys(event).length ? "false" : "true");
    }
  }
});

test("Prove previews from the release and leaves the starter workflow alone", async () => {
  const { module: { toolPrompts } } = await runnerImport("./src/agents.ts");
  const guide = pageText("/docs/prove");
  for (const text of ["go install ./cmd/ci-kit", "ci-kit schema prove", "--sandbox", "--recorded-only",
    "changes[].replay", "coverage[]", "--gate", "--save-contract", "gate.status", "--ai-rounds", "ai.exercised_targets"]) assert.ok(guide.includes(text), text);
  assert.match(toolPrompts.prove, /v0\.5\.0[\s\S]*--dry-run --json/);
  assert.doesNotMatch(toolPrompts.prove, /--trust|--sandbox|v0\.4\.0/);
  const demo = pageText("/examples/prove");
  assert.match(demo, /"function":"price", "args":\[20\]/);
  assert.match(demo, /Blocked · exit 1/);
  assert.match(demo, /"expect":\{"kind":"return","value":20\}/);
  assert.match(demo, /Base\$20.*Head\$18/s);
  assert.match(demo, /\.changes\[\]\.replay/);
  for (const ai of [true, false]) assert.doesNotMatch(template(ai), /ci-kit prove|actions\/prove@/);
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

test("the Examples disclosure links to all eight demos from every page", () => {
  for (const [path, page] of pages) {
    const header = page.match(/<header\b.*?<\/header>/s)?.[0] ?? "";
    assert.match(header, /aria-expanded="false" aria-controls="example-links"/, path);
    const links = header.match(/id="example-links"[^>]*>(.*?)<\/div>/s)?.[1] ?? "";
    for (const id of ["ci-doctor", "lint", "pr-brief", "visual-diff", "prove", "test-check", "license", "release"]) {
      assert.ok(links.includes(`href="/examples/${id}"`), path + " " + id);
      assert.equal(header.split(`href="/examples/${id}"`).length, 2, path + " " + id);
    }
  }
});

test("setup starts offline with no required choices and preserves setup links", () => {
  const home = pages.get("/");
  assert.match(home, /role="switch" aria-checked="false"/);
  assert.match(home, /<details class="customize">/);
  assert.doesNotMatch(home, /<(select|datalist)\b/);
  for (const mode of ["cli", "agents", "jev-lint", "visual-diff", "lint", "pr-brief", "ci-doctor", "prove", "test-check", "license", "release"])
    assert.ok(home.includes('id="start/' + mode + '"'));
  const example = JSON.parse(readFileSync("src/init-preview.json", "utf8"));
  assert.equal(example.dry_run, true);
  assert.deepEqual(example.wrote, []);
  assert.ok(example.presets.includes("typescript"));
  assert.equal(example.files.find((file) => file.path.endsWith("/ci-kit.yml")).preview, template(false));
  assert.deepEqual(example.suggestions.map((item) => item.tool), ["visual-diff", "ci-doctor"]);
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
      assert.match(workflow, /liorheber\/ci-kit\/actions\/release@v0\.6\.1/);
      assert.ok(workflow.includes("audience: " + value));
      assert.equal(workflow.includes('check: "true"'), check);
      assert.doesNotMatch(workflow, /secrets\.|: write|draft:|labels:|memory:/);
      const instructions = release.releaseInstructions(value, check);
      assert.ok(instructions.includes(release.releaseCommand(value, check) + " --json"));
      assert.match(instructions, /quality\.ready/);
    }
  }
});

test("one workflow previews releases independently and diagnoses failed jobs without model calls", async () => {
  const { module: { workflow, defaults, workflowTools } } = await runnerImport("./src/workflows.ts");
  const home = pages.get("/");
  assert.doesNotMatch(home, /setup-target|What to set up/);
  assert.deepEqual(defaults, ["pr-brief", "lint", "release", "ci-doctor"]);
  for (const ai of [false, true]) {
    for (const comments of [false, true]) {
      const { permissions, jobs } = parse(workflow(defaults, "", { ai, comments }));
      assert.deepEqual(Object.keys(jobs), ["review", "release"]);
      assert.equal(permissions["pull-requests"], comments ? "write" : undefined);
      assert.equal(permissions.actions, "read");
      assert.equal(jobs.release.needs, undefined);
      assert.deepEqual(jobs.release.permissions, { actions: "read", contents: "read", "pull-requests": "read" });
      assert.doesNotMatch(JSON.stringify(jobs.release), /secrets\.|write|labels|draft|memory/);
      const [checkout, preview] = jobs.release.steps;
      assert.deepEqual(checkout, jobs.review.steps[0]);
      assert.equal(preview.uses, "liorheber/ci-kit/actions/release@" + actionPin);
      assert.deepEqual(preview.with, { version: "v0.6.1", audience: "developers" });
      for (const { steps } of Object.values(jobs)) {
        assert.deepEqual(steps.at(-1), {
          if: "failure()", uses: "liorheber/ci-kit/actions/ci-doctor@" + actionPin, with: { version: "v0.6.1" },
        });
      }
    }
  }
  const all = workflowTools.map((t) => t.name);
  const { jobs } = parse(workflow(all, "trunk", { ai: true, releaseCheck: true, audience: "customers" }));
  assert.deepEqual(jobs.storybook.permissions, { contents: "read" });
  assert.doesNotMatch(JSON.stringify(jobs.storybook), /secrets\.|ci-doctor|github\.token/);
  assert.equal(jobs.screenshots.steps.at(-1).if, "failure()");
  assert.deepEqual(jobs.release.steps[1].with, { version: "v0.6.1", audience: "customers", check: "true" });
  assert.doesNotMatch(workflow(["release"], "", { ai: true }), /write|secrets\.|actions: read|ci-doctor/);
  assert.throws(() => workflow(["ci-doctor"]));
  assert.doesNotMatch(workflow(["pr-brief", "lint"]), /actions: read|ci-doctor|\/release@/);
});

test("all twelve documentation links use pixel art in the sidebar", () => {
  const sidebar = pages.get("/docs").match(/<nav[^>]*id="chapters"[^>]*>(.*?)<\/nav>/s)[1];
  assert.equal((sidebar.match(/shape-rendering="crispEdges"/g) ?? []).length, 12);
});

test("shared examples open the selected case and carry their own social preview", async () => {
  const { module: { examplePages } } = await runnerImport("./src/examples.ts");
  const { module: { cases } } = await runnerImport("./src/components/doctor-cases.ts");
  const images = new Set();
  for (const { path, title, searchTitle, caseId, tool } of examplePages) {
    const page = pages.get(path);
    assert.ok(page, path);
    assert.ok(page.includes("<h1>" + title + "</h1>"));
    assert.ok(page.includes('property="og:url" content="https://www.ci-kit.com' + path + '"'));
    assert.ok(page.includes('property="og:title" content="' + searchTitle + ' | ci-kit"'));
    const [, image] = page.match(/property="og:image" content="https:\/\/www\.ci-kit\.com(\/share\/[^"]+\.jpg)"/);
    assert.ok(page.includes('name="twitter:image" content="https://www.ci-kit.com' + image + '"'));
    assert.ok(readFileSync("dist" + image).length > 0);
    images.add(image);
    assert.ok(pages.get("/").includes('id="' + path.slice("/examples/".length) + '"'));
    if (tool.name === "ci-doctor") {
      const sample = cases.find(({ id }) => id === caseId);
      const activeLog = page.match(/class="flow-window flow-run case-log".*?<mark>(.*?)<\/mark>/s);
      assert.equal(activeLog?.[1], sample.evidence, path);
      for (const other of cases) if (other !== sample) assert.ok(!page.includes(other.evidence), path);
      const scenes = [...page.matchAll(/data-case="([^"]+)" data-active="(true|false)"/g)];
      assert.deepEqual(scenes.map(([, id]) => id), cases.map(({ id }) => id));
      assert.deepEqual(scenes.filter(([, , active]) => active === "true").map(([, id]) => id), [caseId]);
      assert.ok(page.includes('aria-pressed="true">' + sample.label + '</button>'));
    }
  }
  assert.equal(images.size, cases.length + 7);
});

test("the header and project README both link to Buy Me a Coffee", async () => {
  const { module: { COFFEE } } = await runnerImport("./src/data.ts");
  for (const [path, page] of pages) {
    const header = page.match(/<header\b.*?<\/header>/s)?.[0];
    assert.ok(header?.includes('href="' + COFFEE + '" aria-label="Buy me a coffee"'), path);
  }
  assert.ok(readFileSync("../README.md", "utf8").includes("Buy me a coffee](" + COFFEE + ")"));
});

test("License offers a verified binary and a custom source pin and a read-only workflow with independent scope and strictness", async () => {
  const { module: { licenseWorkflow } } = await runnerImport("./src/license.ts");
  const { module: { archiveUrl, licensePath } } = await runnerImport("./src/setupArchive.ts");
  const example = readFileSync("../actions/license/README.md", "utf8").split("```yaml\n")[1].split("```")[0];
  assert.equal(licenseWorkflow(), example);
  assert.equal(parse(example).jobs.license.steps[1].with.version, "v0.6.1");
  assert.ok(pageText("/docs/license").includes(example.trim()));
  for (const pin of ["main", "v0.6.1", "a".repeat(39), "b".repeat(40) + "\nrun: echo test"])
    assert.throws(() => licenseWorkflow(pin));
  const sha = "a".repeat(40);
  for (const strict of [true, false]) for (const full of [true, false]) {
    const yaml = licenseWorkflow(sha, strict, full);
    checkZip(archiveUrl(yaml, undefined, licensePath), yaml, ".github/workflows/license.yml");
    const { on, permissions, jobs: { license } } = parse(yaml);
    assert.equal(on, "pull_request");
    assert.deepEqual(permissions, { contents: "read" });
    const [checkout, action] = license.steps;
    assert.match(checkout.uses, /^actions\/checkout@[a-f0-9]{40}$/);
    assert.deepEqual(checkout.with, {
      "fetch-depth": 0, "persist-credentials": false, ref: "${{ github.event.pull_request.head.sha }}",
    });
    assert.equal(action.uses, "liorheber/ci-kit/actions/license@" + sha);
    assert.deepEqual(action.with, { version: "source", ...(strict ? { strict: "true" } : {}), ...(full ? { base: "" } : {}) });
    assert.doesNotMatch(yaml, /secrets\.|pull_request_target|REVIEWED_COMMIT_SHA/);
  }
});

test("License examples cover the policy, package evidence and offline limits", async () => {
  const { module: { fontPolicy, examplePolicy, licenseCommands } } = await runnerImport("./src/license.ts");
  const { module: { toolPrompts } } = await runnerImport("./src/agents.ts");
  const demo = pageText("/examples/license");
  const guide = pageText("/docs/license");
  for (const text of ["go install ./cmd/ci-kit", "ci-kit schema license", "--require", "decision.skip_reason",
    "gaps[]", "--strict", "--notices", "--base", examplePolicy]) assert.ok(guide.includes(text), text);
  assert.deepEqual(parse(fontPolicy).license, { requirements: ["Allow commercial use."], obligations: { attribution: "warn" } });
  for (const text of ["Simulated Jev review", "Simulate AI review", "ink-font@2.0.0", "Personal use only", fontPolicy])
    assert.ok(demo.includes(text), text);
  for (const { code } of Object.values(licenseCommands)) assert.match(code, /ci-kit license --offline .*--json/);
  assert.match(toolPrompts.license, /ci-kit license --offline --json/);
  assert.doesNotMatch(toolPrompts.license, /--notices|--ai|v0\.4\.0/);
  for (const ai of [true, false]) assert.doesNotMatch(template(ai), /ci-kit license|actions\/license@/);
});

test("Test Check workflows stay read-only for every language and match the action guide", async () => {
  const { module: { stacks, testCheckWorkflow } } = await runnerImport("./src/testcheck.ts");
  const { module: { archiveUrl, testCheckPath } } = await runnerImport("./src/setupArchive.ts");
  const example = readFileSync("../actions/test-check/README.md", "utf8").split("```yaml\n")[1].split("```")[0];
  assert.equal(testCheckWorkflow(), example);
  assert.ok(pageText("/docs/test-check").includes(example.trim()));
  const seen = new Set();
  for (const stack of Object.keys(stacks)) for (const strict of [true, false]) {
    const yaml = testCheckWorkflow(stack, strict);
    seen.add(yaml);
    checkZip(archiveUrl(yaml, undefined, testCheckPath), yaml, ".github/workflows/test-check.yml");
    const { on, permissions, jobs } = parse(yaml);
    assert.equal(on, "pull_request");
    assert.deepEqual(permissions, { contents: "read" });
    const [checkout, setup, ...rest] = jobs["test-check"].steps;
    assert.deepEqual(checkout.with, {
      "fetch-depth": 0, "persist-credentials": false, ref: "${{ github.event.pull_request.head.sha }}",
    });
    assert.match(setup.uses, new RegExp("^actions/setup-" + stack + "@[a-f0-9]{40}$"));
    const action = rest.at(-1);
    assert.equal(action.uses, "liorheber/ci-kit/actions/test-check@v0.6.1");
    assert.deepEqual(action.with, strict ? { strict: "true" } : undefined);
    assert.doesNotMatch(yaml, /secrets\.|pull_request_target|write/);
  }
  assert.equal(seen.size, 6);
});

test("Test Check examples preview before running code and explain every verdict", async () => {
  const { module: { testCheckCommands } } = await runnerImport("./src/testcheck.ts");
  const { module: { toolPrompts } } = await runnerImport("./src/agents.ts");
  const guide = pageText("/docs/test-check");
  for (const text of ["fails_before", "passes_before", "flaky", "fails_after", "not_comparable", "not_run", "skipped", "accepted",
    "v0.6.1", "test-check: allow", "skipped_files", "--strict", "pull_request_target"]) assert.ok(guide.includes(text), text);
  assert.match(testCheckCommands.preview.code, /--dry-run/);
  const prompt = toolPrompts["test-check"];
  assert.match(prompt, /ci-kit test-check --base "\$BASE" --dry-run --json/);
  assert.match(prompt, /Ask before you drop --dry-run/);
  const demo = pageText("/examples/test-check");
  for (const text of ["Pick one of three new tests", "Doesn’t check the change", "in all 3 runs", "Test a $20 cart instead"])
    assert.ok(demo.includes(text), text);
  for (const ai of [true, false]) assert.doesNotMatch(template(ai), /test-check/);
});

test("every sitemap page is reachable from home through prerendered links", () => {
  const reached = new Set(["/"]);
  for (const path of reached) {
    for (const [, href] of pages.get(path).matchAll(/<a\s[^>]*?href="(\/[^"]*)"/g)) {
      const target = new URL(href, "https://www.ci-kit.com");
      if (pages.has(target.pathname)) reached.add(target.pathname);
    }
  }
  assert.deepEqual(reached, new Set(pages.keys()));
  for (const path of pages.keys()) {
    if (!path.startsWith("/examples/")) continue;
    const guide = pages.get("/docs/" + path.split("/")[2]);
    const article = guide.match(/<article>(.*?)<\/article>/s)[1];
    assert.ok(article.includes(`href="${path}"`), "missing link in guide to " + path);
  }
});

test("sitemap, social cards, canonical tags and structured data agree on the production URLs", () => {
  const site = "https://www.ci-kit.com";
  const robots = readFileSync("dist/robots.txt", "utf8");
  assert.ok(robots.includes("Sitemap: " + site + "/sitemap.xml"));
  const titles = new Set();
  const descriptions = new Set();
  for (const [path, html] of pages) {
    const url = site + path;
    const head = html.split("</head>")[0];
    assert.ok(sitemap.includes(`<loc>${url}</loc>`), path);
    assert.deepEqual([...head.matchAll(/rel="canonical" href="([^"]+)"/g)].map(m => m[1]), [url]);
    assert.ok(head.includes(`property="og:url" content="${url}"`));
    const title = head.match(/<title>([^<]+)<\/title>/)[1];
    const description = head.match(/name="description"\s+content="([^"]+)"/)[1];
    assert.doesNotMatch(title, /undefined/);
    assert.ok(title.length < 60, path + " has a long search title");
    assert.doesNotMatch(head, /<meta[^>]*\bnoindex\b/i);
    assert.equal(html.match(/<h1[ >]/g)?.length, 1, path);
    for (const [tag] of html.matchAll(/<img\s[^>]*>/g)) assert.match(tag, /\salt="[^"]*"/, path);
    assert.ok(head.includes('name="twitter:card" content="summary_large_image"'), path);
    assert.ok(head.includes(`property="og:title" content="${title}"`));
    assert.equal(head.match(/name="twitter:description"\s+content="([^"]+)"/)[1], description);
    assert.equal(head.match(/property="og:description"\s+content="([^"]+)"/)[1], description);
    titles.add(title);
    descriptions.add(description);
    const schema = JSON.parse(head.match(/<script type="application\/ld\+json">(.*?)<\/script>/s)[1]);
    assert.equal(schema["@context"], "https://schema.org");
    if (path === "/") {
      assert.equal(schema["@type"], "SoftwareApplication");
      assert.equal(schema.url, url);
      assert.equal(schema.name, "ci-kit");
      assert.match(html, /ci-kit is an open-source CLI/);
    } else if (path === "/data") {
      assert.equal(schema["@type"], "Dataset");
      assert.equal(schema.url, url);
      assert.ok(schema.distribution.length >= 4);
    } else {
      assert.equal(schema["@type"], "BreadcrumbList");
      assert.equal(schema.itemListElement.at(-1).item, url);
      for (const [i, crumb] of schema.itemListElement.entries()) {
        assert.equal(crumb.position, i + 1);
        assert.ok(sitemap.includes(`<loc>${crumb.item}</loc>`));
      }
    }
  }
  assert.equal(titles.size, pages.size);
  assert.equal(descriptions.size, pages.size);
});

test("Learn articles are linked from the library and agent index, with real section targets", async () => {
  const { module: { groups, articles, learnPath } } = await runnerImport("./src/learn/catalog.ts");
  const index = pages.get("/learn");
  const llms = readFileSync("dist/llms.txt", "utf8");
  assert.ok(pages.get("/").includes('href="/learn"'));
  assert.deepEqual(groups.map(group => group.articles.length), [7, 3, 2, 1, 1]);
  assert.equal(new Set(articles.map(learnPath)).size, articles.length);
  for (const item of articles) {
    const path = learnPath(item);
    const html = pages.get(path);
    assert.ok(index.includes(`href="${path}"`), path);
    assert.ok(llms.includes(`](https://www.ci-kit.com${path})`), path);
    assert.ok(html.includes(`<h1>${item.title}</h1>`));
    assert.ok(html.includes('href="/docs/' + item.tool + '"'));
    assert.equal(new Set([...html.matchAll(/<section id="([^"]+)"/g)].map(m => m[1])).size, item.sections.length);
    assert.ok(html.includes("field-report.md"));
  }
  assert.ok(readFileSync("../.github/ISSUE_TEMPLATE/field-report.md", "utf8").includes("Field report"));
});

test("the essay copies as standalone Markdown and has its own social preview", async () => {
  const { module: { essay, essayMarkdown } } = await runnerImport("./src/learn/essay.ts");
  const html = pages.get("/learn/" + essay.slug);
  for (const label of ["Copy link", "Copy article"]) assert.ok(html.includes(`aria-label="${label}"`), label);
  assert.ok(html.includes(`property="og:image" content="https://www.ci-kit.com${essay.essay.share}"`));
  for (const file of [essay.essay.share, essay.essay.cover]) assert.ok(readFileSync("dist" + file).length > 0);
  const markdown = essayMarkdown(essay);
  assert.match(markdown, /^# The CI tools.*\]\(https:\/\/www\.ci-kit\.com\/examples\/visual-diff\)/s);
  assert.doesNotMatch(markdown, /\]\(\/|undefined/);
});

test("the Go study totals match its ten published observations", () => {
  const { runs, totals } = JSON.parse(readFileSync("dist/reports/v0.5.0/go-test-discovery.json", "utf8"));
  assert.equal(runs.length, 10);
  assert.equal(new Set(runs.map(row => row.head)).size, runs.length);
  const counts = { direct: 0, nearby_only: 0, miss: 0 };
  for (const row of runs) {
    const actual = row.tests.includes(row.changed_test) ? "direct"
      : row.nearby_test === row.changed_test ? "nearby_only" : "miss";
    assert.equal(actual, row.result);
    assert.equal(row.filename_pair, actual === "direct");
    assert.equal(row.scan_limited, false);
    counts[actual]++;
  }
  assert.deepEqual(counts, totals);
  assert.deepEqual(counts, { direct: 8, nearby_only: 1, miss: 1 });
});

test("Learn searches include terms found only in article bodies and tables", async () => {
  const { module: { matchWords } } = await runnerImport("./src/docs.ts");
  const { module: { findArticles, matchExcerpt } } = await runnerImport("./src/learn/catalog.ts");
  assert.equal(findArticles(matchWords("Percy"))[0].slug, "ci-kit-vs-chromatic-vs-percy");
  assert.ok(!findArticles(matchWords("releases/tag")).length);
  assert.equal(findArticles(matchWords("blocks")).length, 1);
  assert.equal(findArticles(matchWords("zzzzzzz")).length, 0);
  for (const word of ["Windows", "JavaScript", "release"]) {
    const reference = findArticles(matchWords(word)).find(article => article.slug === "compatibility");
    assert.ok(matchExcerpt(reference, word).toLowerCase().includes(word.toLowerCase()));
  }
  for (const [query, slug] of [["Windows", "compatibility"], ["JavaScript", "compatibility"],
    ["Storybook", "local-visual-regression-testing"], ["release", "compatibility"]])
    assert.ok(findArticles(matchWords(query)).some(article => article.slug === slug), query);
});

test("the checkout SHA guide compares the PR tips without changing the merge checkout", async () => {
  const { module: { findArticles } } = await runnerImport("./src/learn/catalog.ts");
  const { module: { matchWords } } = await runnerImport("./src/docs.ts");
  const path = "/learn/github-actions-checkout-sha";
  const guide = findArticles(matchWords("actions/checkout bad object"))[0];
  assert.equal("/learn/" + guide.slug, path);
  const page = pages.get(path);
  assert.ok(page.includes('href="/examples/pr-brief"'));
  assert.ok(page.includes(`property="og:image" content="https://www.ci-kit.com${guide.card.image}"`));
  assert.ok(readFileSync("dist" + guide.card.image).length);
  const blocks = guide.sections.flatMap(section => section.blocks);
  const source = blocks.find(item => item.title?.endsWith(".yml")).code;
  const workflow = parse(source);
  assert.equal(workflow.on, "pull_request");
  assert.deepEqual(workflow.permissions, { contents: "read" });
  const [checkout, check] = workflow.jobs.compare.steps;
  assert.match(checkout.uses, /^actions\/checkout@[0-9a-f]{40}$/);
  assert.deepEqual(checkout.with, { "fetch-depth": 0, "persist-credentials": false });
  const { context, evaluate } = eventContext({});
  context.github.event.pull_request.base = { sha: "target" };
  context.github.event.pull_request.head.sha = "topic";
  assert.equal(evaluate(check.env.BASE_SHA), "target");
  assert.equal(evaluate(check.env.HEAD_SHA), "topic");
  assert.ok(check.run.includes('git merge-base "$BASE_SHA" "$HEAD_SHA"'));
  assert.ok(check.run.includes('git diff --shortstat "$common" "$HEAD_SHA" --'));
});
