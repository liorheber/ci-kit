import assert from "node:assert/strict";
import test from "node:test";
import { capture } from "./visual-capture.mjs";
import { detailCrop, markChanges, measureChange } from "./visual-markup.mjs";
import { comment, withGallery, describeChange, publish } from "./visual-comment.mjs";

const context = { head: "a".repeat(40), digest: "1234", run: "https://example.org/run", root: "https://example.org/png" };
const pass = { label: "Site-390", name: "home", status: "pass", pixels: 0, files: [] };
const changed = { ...pass, status: "fail", pixels: 42, files: ["home.base.png", "home.head.png"], details: ["before.detail.png", "after.detail.png"] };
const fresh = { label: "Storybook", name: "tools--lint-passed", status: "new", pixels: 0, files: ["new.png"] };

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
  assert.match(text, /Review new Storybook view · “Lint Passed”/);
  assert.match(text, /Expand \*\*Lint Passed\*\*\. Pick one.*aaaaaaa/);
  assert.ok(text.indexOf("Pick one") > text.lastIndexOf("</details>"));
  assert.equal(text.match(/!\[/g).length, 5);
  assert.ok(text.indexOf("before.detail.png") < text.indexOf("<details><summary>Full screenshots"));
  assert.match(text, /before\.detail\.png\)\]\(https:\/\/example.org\/png\/home.base.png/);
  assert.ok(text.indexOf("after.detail.png") < text.indexOf("Review new Storybook view"));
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

test("contradictory approvals reset both boxes instead of silently choosing one", () => {
  const opts = { ...context, rows: [changed] };
  const previous = comment(opts).replace("- [ ] Approve", "- [X] Approve")
    .replace("- [ ] Request", "- [x] Request");
  assert.equal(comment({ ...opts, previous }), comment(opts));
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

test("new views have individual headings inside one closed gallery", () => {
  const text = comment({ ...context, rows: [fresh, { ...fresh, name: "tools--release" }] });
  assert.match(text, /<details><summary>Review 2 new views/);
  assert.match(text, /#### Lint[\s\S]+#### Release[\s\S]+<\/details>/);
  assert.doesNotMatch(text, /Before \||After \||<details open/);
});

test("detail crops keep the same bounds on both images, including at edges", () => {
  const width = 1440, height = 900;
  const data = Buffer.alloc(width * height * 4);
  const region = { x: 1430, y: 890, width: 10, height: 10 };
  data[data.length - 1] = 87;
  const crop = detailCrop({ width, height, data }, region);
  assert.deepEqual([crop.width, crop.height], [144, 76]);
  assert.equal(crop.data.at(-1), 87);
  data[0] = 33;
  const full = detailCrop({ width, height, data }, { x: 0, y: 0, width, height });
  assert.deepEqual(full.data, data);
});

test("small changes fill the close-up and keep the complete outline", () => {
  const width = 900, height = 600;
  const region = { x: 450, y: 100, width: 117, height: 29 };
  const image = { width, height, data: Buffer.alloc(width * height * 4) };
  markChanges(image, [region]);
  const crop = detailCrop(image, region);
  assert.ok(region.width / crop.width > 0.75);
  const redAt = x => crop.data[(Math.floor(crop.height / 2) * crop.width + x) * 4];
  assert.equal(redAt(0), 0);
  assert.equal(redAt(10), 225);
  assert.equal(redAt(crop.width - 11), 225);
  assert.equal(redAt(crop.width - 1), 0);
});

test("only a confirmed gallery adds a link, leaving the comparison and decisions intact", () => {
  const rows = [changed, fresh, pass];
  const images = new Map([...changed.files, ...changed.details, ...fresh.files].map(file => [file, Buffer.from("png")]));
  const data = { ...context, repo: "org/project", pr: 4, rows, images, mode: "auto" };
  const body = comment(data).replace("- [ ] Approve", "- [x] Approve");
  const result = { number: 6, commit_oid: data.head };
  let request;
  const linked = withGallery(body, data, (url, payload) => {
    request = { url, ...payload };
    return result;
  });
  assert.equal(request.url, "repos/org/project/pulls/4/artifacts/ci-kit-visuals");
  assert.equal(request.type, "embedded_html");
  assert.equal(request.commit_oid, data.head);
  assert.equal(request.body.match(/data:image\/png;base64/g).length, 5);
  assert.match(request.body, /Unchanged views \(1\)/);
  assert.doesNotMatch(request.body, /https?:|fetch\(|<script src=/);
  assert.equal(request.body.match(/<script>/g).length, 1);
  assert.match(request.body, /type="range".*aria-label="Home · Mobile · percentage of before image visible"/);
  assert.match(request.body, /slider.addEventListener\("input", update\)/);
  assert.match(request.body, /<label for="Slide0">Slide<\/label>/);
  assert.equal(linked.replace("\n\n[Open comparison gallery](https://github.com/org/project/pull/4/artifacts/6)", ""), body);
  for (const put of [() => { throw Error("timeout"); }, () => ({}), () => ({ ...result, commit_oid: "old" })]) {
    assert.equal(withGallery(body, data, put), body);
  }
  let calls = 0;
  for (const change of [{ mode: "off" }, { images: new Map() }, { images: new Map([["large", Buffer.alloc(4 << 20)]]) }]) {
    assert.equal(withGallery(body, { ...data, ...change }, () => calls++), body);
  }
  assert.equal(calls, 0);
});

test("the changed badge gets a description from original pixels before markup", () => {
  const width = 60, height = 20;
  const region = { x: 0, y: 0, width, height, position: "top right" };
  function badge(bg, fg, radius) {
    const data = Buffer.alloc(width * height * 4, 255);
    for (let y = 0; y < height; y++) {
      for (let x = 0; x < width; x++) {
        const dx = Math.max(0, radius - Math.min(x, width - 1 - x));
        const dy = Math.max(0, radius - Math.min(y, height - 1 - y));
        if (dx * dx + dy * dy > radius * radius) continue;
        const glyph = x % 5 === 0 && x > 10 && x < 50 && y > 6 && y < 13;
        data.writeUIntBE(glyph ? fg : bg, (y * width + x) * 4, 3);
      }
    }
    return { data, width, height };
  }
  const before = badge(0xffe0e1, 0xa01b32, 2), after = badge(0xa01b32, 0xffffff, 9);
  const appearance = measureChange(before, after, region);
  const description = describeChange({ regions: [region], appearance });
  assert.equal(description, "The 60×20 area (top right) changed from pale red to dark red, with white details and more rounded corners.");
  assert.ok(comment({ ...context, rows: [{ ...changed, description }] }).includes(description));
  assert.equal(measureChange(before, before, region), undefined);
  assert.equal(measureChange(before, { width, data: Buffer.alloc(before.data.length) }, region), undefined);
});

test("report motion or geometry without repeating text from the capture job", () => {
  const region = { width: 60, height: 20, position: "<script>" };
  const result = { regions: [region], appearance: { from: 0, to: "<img>" } };
  assert.equal(describeChange(result), "The 60×20 area is the largest changed region.");
  region.shift = { dx: -2, dy: 3 };
  assert.equal(describeChange(result), "The 60×20 area contains a shift of 2 px left and 3 px down.");
});

test("retry timeouts once with one worker, preserving any visual changes", () => {
  const timeout = { status: "error", message: "chrome screenshot timed out after 30s for http://localhost/private" };
  const diff = { status: "fail", diff_pixels: 42 };
  const run = (...results) => {
    const errors = results.filter(r => r.status === "error").length;
    return { status: errors ? 2 : 0, stdout: JSON.stringify({ errors, results }) };
  };
  const calls = [];
  const report = capture("Storybook", 2, env => {
    calls.push(env);
    return calls.length === 1 ? run(diff, timeout) : run(diff, pass);
  });
  assert.deepEqual(calls, [{}, { GOMAXPROCS: "1" }]);
  assert.deepEqual(report.results, [diff, pass]);
  let attempts = 0;
  assert.throws(() => capture("Storybook", 2, () => ++attempts === 1 ? run(diff, timeout) : run(pass, pass)),
    /Unstable visual comparison/);
  attempts = 0;
  assert.throws(() => capture("Storybook", 2, () => {
    attempts++;
    return run(timeout, timeout);
  }), { message: "Chrome screenshot timed out after one retry (2 captures). Storybook" });
  assert.equal(attempts, 2);
  for (const mixed of [run(timeout, { status: "error", message: "invalid PNG" }), run(timeout), { status: 1, stdout: "" }]) {
    attempts = 0;
    assert.throws(() => capture("Storybook", 2, () => {
      attempts++;
      return mixed;
    }));
    assert.equal(attempts, 1);
  }
});

test("visual snapshots opt out of Vercel and reuse identical trees", () => {
  for (const same of [true, false]) {
    const writes = [];
    const url = publish(new Map([["badge.png", Buffer.from("image")]]), 42, context.head, (route, body, method) => {
      switch (route) {
        case "git/blobs": return { sha: "image" };
        case "git/trees": {
          const config = body.tree.find(entry => entry.path === "site/vercel.json");
          assert.deepEqual(JSON.parse(config.content), { git: { deploymentEnabled: { "ci-kit-visuals": false } } });
          assert.deepEqual(body.tree.map(entry => entry.path), ["site/vercel.json", "badge.png"]);
          return { sha: "snapshot" };
        }
        case "git/matching-refs/heads/ci-kit-visuals":
          return [{ ref: "refs/heads/ci-kit-visuals", object: { sha: "parent" } }];
        case "git/commits/parent": return { tree: { sha: same ? "snapshot" : "old" } };
        case "git/commits":
          assert.deepEqual(body.parents, ["parent"]);
          writes.push("commit");
          return { sha: "next" };
        case "git/refs/heads/ci-kit-visuals":
          assert.equal(method, "PATCH");
          assert.deepEqual(body, { sha: "next", force: false });
          writes.push("update");
          return {};
        default: assert.fail(route);
      }
    });
    assert.ok(url.endsWith(same ? "/parent" : "/next"));
    assert.deepEqual(writes, same ? [] : ["commit", "update"]);
  }
});
