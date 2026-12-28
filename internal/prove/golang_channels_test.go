package prove

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestGoChannelProducerThroughStateCalls(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go unavailable")
	}
	const machine = `package stage
type notice struct { Code int; detail string; internal string }
func (n notice) String() string { return n.detail }
type stage func(*session) stage
type session struct { send chan notice; text string }
func transform(s *session) stage {
 s.send <- notice{3, "first:"+s.text, "hidden"}
 return nil
}
func start(s *session) stage { return transform }
func (s *session) run() {
 defer close(s.send)
 for step:=start; step!=nil; step=step(s) {}
}
`
	const api = `package stage
type Notices <-chan notice
func NoticesFor(text string) Notices {
 s:=&session{make(chan notice),text}
 go s.run()
 return s.send
}
`
	roots := [2]string{t.TempDir(), t.TempDir()}
	for i, source := range []string{machine, strings.Replace(machine, "first:", "second:", 1)} {
		for file, text := range map[string]string{"run.go": source, "api.go": api} {
			if err := os.WriteFile(filepath.Join(roots[i], file), []byte(text), 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
	ctx, cleanup := withGoCache(context.Background())
	defer cleanup()
	ts, err := goTargets(ctx, roots[0], "run.go", []int{7})
	if err != nil {
		t.Fatal(err)
	}
	var target Target
	for _, tt := range ts {
		if tt.Name == "NoticesFor" {
			target = tt
		}
	}
	if target.Path != "api.go" || len(target.Inputs) != 12 || !target.Inputs[0].Typed || encode(target.Inputs[0].Kwargs) != `{"$drain":true}` {
		t.Fatal(encode(target))
	}
	target.Inputs = target.Inputs[:1]
	report := Report{Sources: map[string]int{}}
	cmp := comparison{Report: &report, ctx: ctx, roots: roots}
	cmp.batch(target, &Coverage{Path: target.Path, Function: target.Name})
	if len(report.Changes) != 1 || report.Compared != 1 || report.Changes[0].Function != "NoticesFor" {
		t.Fatal(encode(report))
	}
	c := report.Changes[0]
	const want = `{"closed":true,"items":[{"$string":"first:a","fields":{"Code":{"$reflect":"int","value":3}}}]}`
	if encode(c.Before.Value) != want || encode(c.After.Value) != strings.Replace(want, "first:", "second:", 1) {
		t.Fatal(encode(c))
	}
	_, tok, _ := strings.Cut(c.Replay, "--replay ")
	cases, err := loadCases(Options{Replay: tok})
	if err != nil || len(cases) != 1 || !cases[0].Typed {
		t.Fatal(err, encode(cases))
	}
	r, reason := pair(ctx, roots, target, []Input{cases[0].Input})
	if reason != "" || encode(r[0][0]) != encode(c.Before) || encode(r[1][0]) != encode(c.After) {
		t.Fatal(reason, encode(r))
	}
}

func TestGoChannelBoundaries(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go unavailable")
	}
	const source = `package feeds
import ("io";"strings")
type opaque struct { private string }
type broken struct { private bool }
func (b broken) String() string { panic("opaque") }
type stall struct { private bool }
func (s stall) String() string { select{} }
var touched bool
func Pending() <-chan int { return nil }
func Partial() <-chan int { touched=true; c:=make(chan int,1); c<-1; return c }
func Closed() chan int {
 if touched { panic("contaminated") }
 c:=make(chan int); close(c);return c
}
func Items(n int) chan int { c:=make(chan int,n); for i:=0;i<n;i++ {c<-i}; close(c); return c }
func Wrong() chan<- int { panic("must not run") }
func Extra() (chan int,bool) { panic("must not run") }
func Bad() chan interface{} { c:=make(chan interface{},1); c<-opaque{"hidden"};close(c);return c }
func Panic() chan interface{} { c:=make(chan interface{},1); c<-broken{};close(c);return c }
func Wait() chan interface{} { c:=make(chan interface{},1); c<-stall{};close(c);return c }
func Long() chan string {c:=make(chan string,1);c<-strings.Repeat("x",17000);close(c);return c}
func Bytes(r io.Reader) chan string {
 c:=make(chan string)
 go func(){ b,_:=io.ReadAll(r); c<-string(b); close(c) }()
 return c
}
func Select(partial bool) chan int {
 if partial {touched=true; return make(chan int)}
 return Closed()
}
func Prepare() {touched=true}
func Inspect() chan bool { c:=make(chan bool,1); c<-touched; close(c);return c }
func Flag(add bool) chan bool { if add {Prepare()}; return Inspect() }
`
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "feeds.go"), []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cleanup := withGoCache(context.Background())
	defer cleanup()
	target := Target{Path: "feeds.go", Name: "Closed"}
	call := func(f string, args ...any) Input {
		return Input{Typed: true, Step: f, Args: args, Kwargs: map[string]any{"$drain": true}}
	}
	untyped, bad := call("Closed"), call("Closed")
	untyped.Typed = false
	bad.Kwargs["$drain"] = "true"
	checks := []struct {
		in   Input
		skip string
		want string
	}{
		{call("Pending"), "go_stream_pending", ""},
		{call("Partial"), "go_stream_timeout", ""},
		{call("Closed"), "", `{"closed":true,"items":[]}`},
		{call("Wrong"), "go_stream_unsupported", ""},
		{call("Extra"), "go_stream_unsupported", ""},
		{call("Bad"), "go_stream_unsupported", ""},
		{call("Panic"), "go_stream_unsupported", ""},
		{call("Wait"), "go_stream_timeout", ""},
		{call("Long"), "go_stream_limit", ""},
		{call("Items", 65), "go_stream_limit", ""},
		{untyped, "go_stream_unsupported", ""},
		{bad, "go_stream_unsupported", ""},
		{Input{Step: "Closed"}, "go_result", ""},
		{call("Items", 64), "", `"value":63`},
		{call("Bytes", "abc"), "", `"value":"abc"`},
	}
	for _, check := range checks {
		in := check.in
		target.Name, in.Step = in.Step, ""
		results, err := goRun(ctx, root, target, []Input{in})
		if err != nil {
			t.Fatal(err)
		}
		out := results[0]
		if check.skip != "" {
			if out.Kind != "unsupported" || out.Value != check.skip || out.After != nil {
				t.Errorf("%s: got %s, want %s", target.Name, encode(out), check.skip)
			}
			continue
		}
		if out.Kind != "return" || !strings.Contains(encode(out.Value), check.want) {
			t.Errorf("%s: %s", target.Name, encode(out))
		}
		if target.Name == "Bytes" && !strings.Contains(encode(out.After), `"bytes"`) {
			t.Error("did not capture reader consumption")
		}
	}
	target.Name = "Select"
	results, err := goRun(ctx, root, target, []Input{call("", true), call("", false)})
	if err != nil || results[0].Value != "go_stream_timeout" || results[1].Kind != "return" {
		t.Fatal(err, encode(results))
	}
	target.Name = "Inspect"
	results, err = goRun(ctx, root, target, []Input{{Source: "setup", Step: "Prepare"}, call("")})
	if err != nil || !strings.Contains(encode(results[1].Value), `"value":true`) {
		t.Fatal(err, encode(results))
	}
	target.Name = "Flag"
	prior := call("", true)
	prior.Source = "setup"
	results, err = goRun(ctx, root, target, []Input{prior, call("", false)})
	if err != nil || !strings.Contains(encode(results[1].Value), `"value":true`) {
		t.Fatal(err, encode(results))
	}
}
