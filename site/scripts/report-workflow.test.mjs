import { Lexer, Parser, Evaluator, data } from "@actions/expressions";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { test } from "node:test";
import { parse } from "yaml";

const workflow = parse(readFileSync("../.github/workflows/pr-checks.yml", "utf8"));
const example = parse(readFileSync("../docs/reports.md", "utf8").split("```yaml\n")[1].split("\n```")[0]);

function enabled(condition, { fork = false, actor = "dev", author = "dev" }) {
  const github = {
    repository: "owner/project", actor,
    event: { pull_request: {
      user: { login: author },
      head: { repo: { full_name: fork ? "fork/project" : "owner/project" } },
    } },
  };
  const tokens = new Lexer(condition).lex().tokens;
  const expr = new Parser(tokens, ["github"], []).parse();
  return new Evaluator(expr, JSON.parse(JSON.stringify({ github }), data.reviver)).evaluate().value;
}

test("PR builds run with read access and no publishing credentials", () => {
  const build = workflow.jobs["ci-kit"];
  assert.deepEqual(workflow.permissions, { contents: "read", "pull-requests": "read" });
  assert.equal(build.permissions, undefined);
  assert.equal(build.if, undefined);
  assert.doesNotMatch(JSON.stringify(build), /secrets\.|--comment|--publish-assets/);
});

for (const [name, config, reports] of [
  ["PR checks", workflow, ["pr-brief", "release", "lint"]],
  ["documented job", example, ["pr-brief"]],
]) {
  test(name + " publishes from pinned actions only on trusted PRs", () => {
    const job = config.jobs.publish;
    const bot = "dependabot[bot]";
    assert.equal(enabled(job.if, {}), true);
    for (const event of [{ fork: true }, { actor: bot }, { author: bot }]) {
      assert.equal(enabled(job.if, event), false);
    }
    assert.deepEqual(job.permissions, { contents: "write", "pull-requests": "write" });
    const actions = job.steps.filter(step => step.uses);
    for (const step of actions) assert.match(step.uses, /@[a-f0-9]{40}$/);
    assert.equal(actions.find(step => step.uses.startsWith("actions/checkout@")).with["persist-credentials"], false);
    const publishers = actions.filter(step => step.uses.startsWith("liorheber/ci-kit/"));
    assert.deepEqual(publishers.map(step => step.uses.split("@")[0].split("/").pop()), reports);
    for (const step of publishers) {
      assert.equal(step.with.version, "source");
      assert.equal(step.with["publish-assets"], "true");
      if (step.id !== "brief") assert.equal(step.with.comment, "true");
    }
  });
}
