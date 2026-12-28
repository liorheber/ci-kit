package prove

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestJSQueueFactoryGeneration(t *testing.T) {
	ctx := context.Background()
	root := nodeFixture(t, map[string]string{"api.mjs": `export function make(worker, concurrency = 1, payload = 2) {
  let waiting = [], busy = 0, pushed = 0
  function run() {
    if (busy >= concurrency || waiting.length < payload) return
    const batch = waiting.splice(0, payload)
    busy++
    worker(batch.map(t => t.item), (err, values) => {
      if (pushed < 2) throw Error('expected asynchronous worker')
      busy--
      batch.forEach((t,i) => t.cb(err, values[i] * 3))
      run()
    })
  }
  return { push(item, cb) { pushed++; waiting.push({item, cb}); run() } }
}
export function alternative(worker, concurrency) {
  return { push(item, cb) { worker(item, cb) } }
}
export function unrelated(worker, concurrency, other) { return other }`})
	ts, err := jsTargets(ctx, root, "api.mjs", []int{10, 17, 19})
	if err != nil || len(ts) != 3 {
		t.Fatal(len(ts), err)
	}
	for _, target := range ts {
		var calls []Input
		for _, in := range target.Inputs {
			if in.Typed && in.Source == "generated" {
				calls = append(calls, in)
			}
		}
		if target.Name == "unrelated" {
			if len(calls) != 0 {
				t.Fatal("unexpected queue", calls)
			}
			continue
		}
		out, err := jsRun(ctx, root, target, calls)
		if err != nil || len(out) != len(calls) {
			t.Fatal(err, out)
		}
		for i, r := range out {
			if r.Kind != "return" || r.opaque || r.After != nil {
				t.Fatalf("%v: %+v", calls[i], r)
			}
		}
		if target.Name == "alternative" {
			if len(calls) != 2 || encode(out[0].Value) != `{"$js":"queue","value":[["worker",1],["worker",2],["complete",0,[null,1]],["complete",1,[null,2]]]}` {
				t.Fatal(calls, encode(out))
			}
			continue
		}
		if len(calls) != 5 || encode(calls[0].Args) != `[{"$queue":[1,2]},1,1]` {
			t.Fatal(calls)
		}
		if encode(out[0].Value) != `{"$js":"queue","value":[["worker",[1]],["complete",0,[null,3]],["worker",[2]],["complete",1,[null,6]]]}` ||
			encode(out[1].Value) != `{"$js":"queue","value":[["worker",[1,2]],["complete",0,[null,3]],["complete",1,[null,6]]]}` ||
			encode(out[1]) != encode(out[4]) || encode(out[0]) == encode(out[2]) {
			t.Fatal(encode(out))
		}
	}
}

func TestJSQueueUnsupported(t *testing.T) {
	ctx := context.Background()
	root := nodeFixture(t, map[string]string{"api.mjs": `export function create(worker, concurrency, payload) {
  if (payload === 2) return {push(item, cb) {worker(item, () => cb(null, {get count() { return 1 }}))}}
  if (payload === 3) return {push(item, cb) {worker(item, cb); cb()}}
  if (payload === 4) return {push(item, cb) {worker(Array(129).fill(item), cb)}}
  if (concurrency === 1) return {get push() { return (value, cb) => worker(value, cb) }}
  if (concurrency === 2) return Object.create({push(value, cb) { worker(value, cb) }})
  return {push(value, cb) {
    if (concurrency === 3) return
    if (concurrency === 4) return worker(value, () => cb(null, () => 1))
    if (concurrency === 5) return worker(value, () => { cb(); cb() })
    if (concurrency === 6) return worker(value, () => cb(new TypeError('private message')))
    if (concurrency === 7) return worker(value, () => { if (value === 1) cb() })
    if (concurrency === 8) return worker(value, cb)
  }}
}`})
	var inputs []Input
	for i := 1; i <= 8; i++ {
		inputs = append(inputs, Input{Typed: true, Args: []any{map[string]any{"$queue": []int{1, 2}}, i, 1}})
	}
	for i := 2; i <= 4; i++ {
		inputs = append(inputs, Input{Typed: true, Args: []any{map[string]any{"$queue": []int{1, 2}}, 1, i}})
	}
	out, err := jsRun(ctx, root, Target{Path: "api.mjs", Name: "create"}, inputs)
	if err != nil || len(out) != len(inputs) {
		t.Fatal(err, out)
	}
	for i, r := range out {
		switch i + 1 {
		case 6:
			if encode(r.Value) != `{"$js":"queue","value":[["worker",1],["worker",2],["error",0,"TypeError",[]],["error",1,"TypeError",[]]]}` {
				t.Fatal(encode(r))
			}
		case 8:
			if r.Kind != "return" {
				t.Fatal(i+1, r)
			}
		default:
			if r.Kind != "unsupported" {
				t.Fatal(i+1, r)
			}
		}
	}
}

func TestJSQueueFixtureValidation(t *testing.T) {
	root := nodeFixture(t, map[string]string{"api.mjs": `export function echo(x) { return x }`})
	var calls []Input
	if err := json.Unmarshal([]byte(`[
		{"args":[{"$queue":[1,2]}]},
		{"typed":true,"args":[{"$literal":{"$queue":[1,2]}}]},
		{"typed":true,"args":[{"$queue":[1,2],"priorities":[1]}]},
        {"typed":true,"args":[{"$queue":[1],"priorities":[null]}]},
        {"typed":true,"args":[{"$queue":[]}]},
		{"typed":true,"args":[{"$queue":[1],"other":1}]},
		{"typed":true,"args":[{"$queue":[1,2,3,4,5,6,7,8,9]}]},
		{"typed":true,"args":[{"$queue":[1]},0]},
		{"typed":true,"args":[{"$queue":[1]},1,1,1]},
		{"typed":true,"args":[{"$queue":[{}]}]},
		{"typed":true,"args":[{"value":{"$queue":[1]}}]}
	]`), &calls); err != nil {
		t.Fatal(err)
	}
	out, err := jsRun(context.Background(), root, Target{Path: "api.mjs", Name: "echo"}, calls)
	if err != nil || len(out) != len(calls) || encode(out[0].Value) != `{"$queue":[1,2]}` || encode(out[0]) != encode(out[1]) {
		t.Fatal(err, encode(out))
	}
	for _, r := range out[2:] {
		if r.Kind != "invalid_fixture" {
			t.Fatal(r)
		}
	}
}

func TestJSQueuePayloadOnlyAndConstructor(t *testing.T) {
	ctx := context.Background()
	root := nodeFixture(t, map[string]string{"api.mjs": `export function collect(worker, payload = 2) {
  return { push(item, cb) { worker([item], cb) } }
}
export class Handler {
  constructor(id) { this.id = id }
  accept(worker, concurrency) { return this.id }
}`})
	ts, err := jsTargets(ctx, root, "api.mjs", []int{2, 6})
	if err != nil || len(ts) != 2 {
		t.Fatal(len(ts), err)
	}
	var fixtures []Input
	for _, target := range ts {
		for _, in := range target.Inputs {
			if !in.Typed {
				continue
			}
			if target.Name != "collect" {
				t.Fatal("unexpected constructor queue", target.Name)
			}
			fixtures = append(fixtures, in)
		}
	}
	if len(fixtures) != 3 || len(fixtures[2].Args) != 1 {
		t.Fatal(fixtures)
	}
	out, err := jsRun(ctx, root, Target{Path: "api.mjs", Name: "Handler.prototype.accept"}, fixtures)
	if err != nil || len(out) != len(fixtures) || out[0].Kind != "invalid_fixture" {
		t.Fatal(err, out)
	}
}

func TestJSQueuePriorityReplay(t *testing.T) {
	ctx := context.Background()
	const source = `function wrap(worker) { return {} }
export default function(worker, concurrency) {
  const queue = wrap(worker);
  queue.push = function(item, priority, callback) {
    worker(item, (err, result) => callback(err, result + priority));
  };
  return queue;
}`
	roots := [2]string{
		nodeFixture(t, map[string]string{"api.mjs": source}),
		nodeFixture(t, map[string]string{"api.mjs": strings.Replace(source, "result + priority", "result", 1)}),
	}
	ts, err := jsTargets(ctx, roots[0], "api.mjs", []int{5})
	if err != nil || len(ts) != 1 || len(ts[0].Inputs) == 0 {
		t.Fatal(err, ts)
	}
	tt := ts[0]
	tt.Inputs = tt.Inputs[:1]
	report := Report{Sources: map[string]int{}}
	cmp := comparison{Report: &report, ctx: ctx, roots: roots}
	cmp.batch(tt, &Coverage{Path: tt.Path, Function: tt.Name})
	if len(report.Changes) != 1 {
		t.Fatal(encode(report))
	}
	change := report.Changes[0]
	_, token, _ := strings.Cut(change.Replay, "--replay ")
	cases, err := loadCases(Options{Replay: token})
	if err != nil || len(cases) != 1 || !strings.Contains(encode(cases[0].Args), `"priorities":[3,2,1]`) {
		t.Fatal(err, encode(cases))
	}
	r, reason := pair(ctx, roots, tt, []Input{cases[0].Input})
	if reason != "" || encode(r[0][0]) != encode(change.Before) || encode(r[1][0]) != encode(change.After) || !strings.Contains(encode(change.Before), `["complete",0,[null,4]]`) {
		t.Fatal(reason, encode(r))
	}
}

func TestJSQueueRecognitionUsesCallShape(t *testing.T) {
	ctx := context.Background()
	root := nodeFixture(t, map[string]string{"api.mjs": `export function send(deliver) {
  return {push: (message, finish) => deliver(message, finish)}
}
export const ordered = (apply, capacity) => ({
  push(x, rank, end) { apply(x, (err,v) => end(err,v+rank)) }
})
export function plain(x, y) {
  return {push(a,b) { return x+y+a+b }}
}
export function conflict(cb) {
  return cb ? {push(a,b){cb(a,b)}} : {push(a,b,c){cb(a,c)}}
}`})
	ts, err := jsTargets(ctx, root, "api.mjs", []int{2, 5, 8, 11})
	if err != nil || len(ts) != 4 {
		t.Fatal(err, encode(ts))
	}
	for _, target := range ts {
		var probes []Input
		for _, in := range target.Inputs {
			if in.Typed {
				probes = append(probes, in)
			}
		}
		if target.Name == "plain" || target.Name == "conflict" {
			if len(probes) != 0 {
				t.Fatal(target.Name, encode(probes))
			}
			continue
		}
		if len(probes) == 0 {
			t.Fatal("missing structural probes", target.Name)
		}
		out, err := jsRun(ctx, root, target, probes)
		if err != nil || len(out) != len(probes) || out[0].Kind != "return" {
			t.Fatal(err, encode(out))
		}
		if strings.Contains(encode(probes[0]), "priorities") != (target.Name == "ordered") {
			t.Fatal(target.Name, encode(probes))
		}
	}
}
