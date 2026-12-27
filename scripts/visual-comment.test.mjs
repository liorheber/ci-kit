import assert from "node:assert/strict";
import test from "node:test";
import { comment } from "./visual-comment.mjs";

const context = { head: "a".repeat(40), digest: "1234", run: "https://example.org/run", root: "https://example.org/png" };
const pass = { label: "Site-390", name: "home", status: "pass", pixels: 0, files: [] };
const changed = { ...pass, status: "fail", pixels: 42, files: ["home.base.png", "home.head.png", "home.diff.png"] };
const fresh = { label: "Storybook", name: "tools--lint", status: "new", pixels: 0, files: ["new.png"] };

test("a clean run has a count and no approval task", () => {
  const text = comment({ ...context, rows: [pass] });
  assert.match(text, /No visual changes.*1 capture/);
  assert.doesNotMatch(text, /Approve visuals|Request visual changes|!\[/);
});

test("show before, after and difference only for changed captures", () => {
  const text = comment({ ...context, rows: [changed, fresh, pass] });
  assert.match(text, /1 changed · 1 new · 1 unchanged/);
  assert.match(text, /42 changed pixels/);
  assert.match(text, /Before \| After \| Difference/);
  assert.match(text, /New baseline/);
  assert.equal(text.match(/!\[/g).length, 4);
  assert.ok(text.includes("- [ ] Approve visuals") && text.includes("- [ ] Request visual changes"));
});

test("retain a decision only for an identical comparison of the same revision", () => {
  const opts = { ...context, rows: [changed] };
  for (const choice of ["Approve visuals", "Request visual changes"]) {
    const checked = "- [x] " + choice;
    const previous = comment(opts).replace("- [ ] " + choice, checked);
    assert.ok(comment({ ...opts, previous }).includes(checked));
    assert.ok(!comment({ ...opts, previous, head: "b".repeat(40) }).includes(checked));
    assert.ok(!comment({ ...opts, previous, digest: "5678" }).includes(checked));
  }
});

test("artifact-only comments list affected views and include a direct download", () => {
  const text = comment({ ...context, root: "", rows: [pass, fresh, changed], artifact: "https://example.org/artifact" });
  assert.match(text, /tools--lint · New baseline/);
  assert.match(text, /home · 42 changed pixels/);
  assert.ok(text.includes("[Download screenshots and JSON](https://example.org/artifact)"));
  assert.doesNotMatch(text, /!\[/);
});
