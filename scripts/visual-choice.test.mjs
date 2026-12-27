import { test } from "node:test";
import assert from "node:assert/strict";
import { reconcile } from "./visual-choice.mjs";

const head = "a".repeat(40);
const repo = { full_name: "team/project" };
const pull = { state: "open", head: { sha: head, repo }, base: { repo } };
const user = { login: "github-actions[bot]" };
const body = (a,b) => `<!-- ci-kit:visual-review -->\n## Review\n<!-- reviewed:${head}:${"b".repeat(64)} -->\n\n- [${a}] Approve visuals\n- [${b}] Request visual changes`;
function edit(from, after = body("x","x")) {
  return { comment: { user, body: after, id: 15 }, issue: { number: 42, pull_request: {} }, changes: { body: { from } } };
}

test("A second tick supersedes the first only for the live comparison", () => {
  for (const [from, expected] of [[body("x"," "),body(" ","x")], [body(" ","x"),body("x"," ")], [body(" "," "),body(" "," ")]]) {
    const event = edit(from);
    const patches = [];
    reconcile(event, (route, data) => {
      if (route === "pulls/42") return pull;
      assert.equal(route, "issues/comments/15");
      if (data) patches.push(data.body);
      return event.comment;
    });
    assert.deepEqual(patches,[expected]);
  }
});

test("Ignore other authors, new revisions, forks, single choices and racing edits", () => {
  const event = edit(body("x"," "));
  for (const [e,pr,current] of [
    [{...event,comment:{...event.comment,user:{login:"other"}}},pull,event.comment],
    [event,{...pull,head:{...pull.head,sha:"other"}},event.comment],
    [event,{...pull,head:{...pull.head,repo:{full_name:"fork/project"}}},event.comment],
    [edit(body("x"," "),body(" ","x")),pull,event.comment],
    [event,pull,{...event.comment,body:"newer"}],
  ]) {
    reconcile(e, (path,data) => { assert.equal(data,undefined); return path==="pulls/42" ? pr : current; });
  }
});
