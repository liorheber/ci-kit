import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { test } from "node:test";
import { runnerImport } from "vite";

const index = readFileSync("dist/llms.txt", "utf8");
const guide = readFileSync("dist/docs/agents.md", "utf8");
const html = readFileSync("dist/docs/agents/index.html", "utf8");

test("the agent index links every exported guide and example and identifies the CLI version", async () => {
  const { module: { ACTION_REF } } = await runnerImport("./src/data.ts");
  const sitemap = readFileSync("dist/sitemap.xml", "utf8");
  for (const [, url] of sitemap.matchAll(/<loc>(https:\/\/www\.ci-kit\.com\/(?:docs|examples|learn)[^<]*)<\/loc>/g))
    assert.ok(index.includes(`](${url})`), url);
  for (const file of [index, guide]) {
    assert.ok(!file.includes("https://ci-kit.com/"));
    assert.ok(file.includes(ACTION_REF));
    assert.doesNotMatch(file, /<html|<script|localhost|file:\/\//i);
  }
  assert.ok(index.includes("](https://www.ci-kit.com/docs/agents.md)"));
  assert.match(html, /rel="alternate" type="text\/markdown" href="\/docs\/agents.md"/);
});

test("the guide and its Markdown version share the same read-only prompts", async () => {
  const { module: { reviewPrompt, doctorPrompt, agentRules } } = await runnerImport("./src/agents.ts");
  const text = html.replaceAll("&quot;", '"').replaceAll("&lt;", "<").replaceAll("&gt;", ">");
  for (const block of [reviewPrompt, doctorPrompt, agentRules]) {
    assert.ok(guide.includes(block));
    assert.ok(text.includes(block));
  }
  for (const prompt of [reviewPrompt, doctorPrompt]) {
    assert.match(prompt, /read-only/);
    assert.doesNotMatch(prompt, /--(ai|source|apply|remember|fix-branch|comment|draft)\b/);
    for (const [, command, flags] of prompt.matchAll(/^ci-kit (?!schema)([\w-]+)(.*)$/gm)) {
      assert.ok(prompt.includes("ci-kit schema " + command));
      assert.ok(flags.includes("--json"));
    }
  }
  assert.match(reviewPrompt, /ci-kit lint .*--offline/);
  assert.match(doctorPrompt, /ci-kit ci-doctor --run "\$RUN_URL"/);
});

test("each featured tool has a matching agent prompt in the Markdown guide", async () => {
  const { module: { examples } } = await runnerImport("./src/examples.ts");
  const { module: { toolPrompts } } = await runnerImport("./src/agents.ts");
  for (const { name } of examples) {
    const prompt = toolPrompts[name];
    assert.ok(guide.includes(prompt), name);
    assert.ok(prompt.includes("ci-kit schema " + name + "\nci-kit " + name + " "), name);
    assert.match(prompt, / --json\n/);
    assert.match(prompt, /read-only/);
    assert.doesNotMatch(prompt, /--(ai|source|apply|remember|fix-branch|comment|draft)\b/);
  }
  assert.match(toolPrompts["visual-diff"], /--base-png .*--head-png .*--output-dir /);
});
