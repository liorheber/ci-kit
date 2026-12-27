import assert from "node:assert/strict";
import test from "node:test";
import { markChanges } from "./visual-markup.mjs";
import { comment } from "./visual-comment.mjs";

const context = { head: "a".repeat(40), digest: "1234", run: "https://example.org/run", root: "https://example.org/png" };
const pass = { label: "Site-390", name: "home", status: "pass", pixels: 0, files: [] };
const changed = { ...pass, status: "fail", pixels: 42, files: ["home.base.png", "home.head.png"] };
const fresh = { label: "Storybook", name: "tools--lint", status: "new", pixels: 0, files: ["new.png"] };

test("a clean run has a count and no approval task", () => {
  const text = comment({ ...context, rows: [pass] });
  assert.match(text, /No visual changes.*1 capture/);
  assert.doesNotMatch(text, /Approve visuals|Request visual changes|!\[/);
});

test("show before and after only for changed captures", () => {
  const text = comment({ ...context, rows: [changed, fresh, pass] });
  assert.match(text, /1 changed · 1 new · 1 unchanged/);
  assert.match(text, /42 changed pixels/);
  assert.match(text, /Before \| After/);
  assert.match(text, /New views/);
  assert.equal(text.match(/!\[/g).length, 3);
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

test("the same bounds are visible on light and dark captures without obscuring the change", () => {
  for (const bg of [0, 255]) {
    const image = { width: 60, height: 60, data: Buffer.alloc(60 * 60 * 4, bg) };
    const offset = (x, y) => (60 * y + x) * 4;
    markChanges(image, [{ x: 22, y: 22, width: 5, height: 5 }]);
    assert.equal(image.data[offset(14, 14)], 225);
    assert.equal(image.data[offset(22, 22)], bg);
    assert.equal(image.data[offset(5, 5)], bg);
    markChanges(image, [{ x: 59, y: 59, width: 1, height: 1 }]);
    assert.equal(image.data[offset(58, 58)], 225);
  }
});
