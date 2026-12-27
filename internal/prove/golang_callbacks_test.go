package prove

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestGoCallbackFixtures(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go unavailable")
	}
	const src = `package handlers
import (h "net/http"; r "reflect")
type Notify func(int) bool
type Hook = Notify
func Run(f Hook) bool { return f(7) }
func Many(f func()){ for i:=0;i<33;i++{ f() } }
func Visit(f func(...int)){ f(1,2); f(3) }
func Filter(next h.Handler) h.Handler {
 return h.HandlerFunc(func(w h.ResponseWriter,r *h.Request){
  w.Header().Set("X-Filter","a")
  r.Header.Set("X-Forwarded","yes")
  next.ServeHTTP(w,r); w.Header().Set("X-Filter","late")
 })
}
func Serve(w h.ResponseWriter, r *h.Request) {w.WriteHeader(201); w.Write([]byte(r.URL.Path))}
type Web func(h.ResponseWriter,*h.Request)
func Wrap(next Web) Web {return next}
func Echo(x any)any{return x}
func Never()h.Handler{return nil}
func Bad(f func(chan int)){ f(make(chan int)) }
func Kind(t r.Type) r.Type {return t}
func Binary(w h.ResponseWriter){ w.Header().Set("X-Sent","ok"); w.Write([]byte{255}); w.Header().Set("X-Late","ignore") }
type Middleware func(h.Handler) h.Handler
func Headers(keys ...string) Middleware {
 return func(next h.Handler) h.Handler {return Filter(next)}
}
func NoHandler() func(h.HandlerFunc) h.HandlerFunc {
 return func(next h.HandlerFunc) h.HandlerFunc {return nil}
}

`
	roots := [2]string{t.TempDir(), t.TempDir()}
	for i, text := range []string{src, strings.NewReplacer("f(7)", "f(9)", `"X-Filter","a"`, `"X-Filter","b"`).Replace(src)} {
		if err := os.WriteFile(filepath.Join(roots[i], "sample.go"), []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cleanup := withGoCache(context.Background())
	defer cleanup()
	ts, err := goTargets(ctx, roots[0], "sample.go", []int{5, 6, 7, 8, 15, 17, 24, 27})
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]Target{}
	for _, tt := range ts {
		byName[tt.Name] = tt
	}
	first := func(name string) Input {
		t.Helper()
		x := byName[name]
		if len(x.Inputs) == 0 || !x.Inputs[0].Typed {
			t.Fatalf("no typed %s: %s", name, encode(x))
		}
		in := x.Inputs[0]
		in.Step = name
		return in
	}
	run, filter := first("Run"), first("Filter")
	if encode(run.Args) != `[{"$callback":"zero"}]` || encode(filter.Args) != `[{"$handler":true}]` || encode(filter.Kwargs) != `{"$serve":"/"}` {
		t.Fatal(encode(run), encode(filter))
	}
	bad := filter
	bad.Typed = false
	cb := run
	cb.Typed = false
	calls := []Input{run, filter, first("Visit"), first("Serve"), first("Wrap"), first("Many"), bad, cb,
		{Step: "Run", Typed: true, Args: []any{map[string]any{"$callback": "zero", "extra": true}}},
		{Step: "Bad", Typed: true, Args: run.Args},
		{Step: "Never", Typed: true, Args: []any{}, Kwargs: filter.Kwargs},
		{Step: "Filter", Typed: true, Args: filter.Args, Kwargs: map[string]any{"$serve": "invalid"}},
		{Step: "Echo", Typed: true, Args: run.Args},
		{Step: "Echo", Typed: true, Args: filter.Args},
		{Step: "Binary", Typed: true, Args: []any{map[string]any{"$response": true}}},
	}
	out, err := goRun(ctx, roots[0], byName["Run"], calls)
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range []string{`"calls":[[7]]`, `"X-Forwarded":["yes"]`, `"calls":[[[1,2]],[[3]]]`, `"body":"/"`, `"status":204`} {
		if out[i].Kind != "return" || !strings.Contains(encode(out[i]), want) {
			t.Errorf("%s: %s", want, encode(out[i]))
		}
	}
	if out[0].Value != false || !strings.Contains(encode(out[1].Value), `"X-Filter":["a"]`) {
		t.Fatal(encode(out))
	}
	for i, r := range out[5:12] {
		if r.Kind != "unsupported" {
			t.Errorf("bad fixture %d: %s", i, encode(r))
		}
	}
	if encode(out[12].Value) != encode(run.Args[0]) || encode(out[13].Value) != encode(filter.Args[0]) {
		t.Fatal("data changed")
	}
	if got := encode(out[14]); !strings.Contains(got, `"$bytes":"/w=="`) || !strings.Contains(got, `"X-Sent":["ok"]`) || strings.Contains(got, "X-Late") {
		t.Errorf("binary response or sent headers: %s", got)
	}
	kinds, err := goRun(ctx, roots[0], Target{Path: "sample.go", Name: "Kind"}, []Input{
		{Args: []any{5}}, {Args: []any{"abc"}}, {Args: []any{[]any{1}}}, {Args: []any{nil}},
	})
	if err != nil || len(kinds) != 4 || encode(kinds[0].Value) != `{"$type":"int"}` || encode(kinds[1].Value) != `{"$type":"string"}` || encode(kinds[2].Value) != `{"$type":"[]interface {}"}` || kinds[3].Value != nil {
		t.Fatal(err, encode(kinds))
	}
	web, err := goRun(ctx, roots[0], byName["Headers"], []Input{first("Headers"), first("NoHandler")})
	if err != nil || len(web) != 2 || web[0].Kind != "return" || !strings.Contains(encode(web[0].Value), `"downstream":{"calls":[[`) || web[1].Kind != "unsupported" {
		t.Fatal(err, encode(web))
	}
	for _, name := range []string{"Run", "Filter", "Headers"} {
		tt := byName[name]
		tt.Inputs = tt.Inputs[:1]
		report := Report{Sources: map[string]int{}}
		cmp := comparison{Report: &report, ctx: ctx, roots: roots}
		cmp.batch(tt, &Coverage{Path: tt.Path, Function: tt.Name})
		if len(report.Changes) != 1 {
			t.Fatalf("no confirmed difference %s: %s", name, encode(report))
		}
		change := report.Changes[0]
		_, token, _ := strings.Cut(change.Replay, "--replay ")
		cases, err := loadCases(Options{Replay: token})
		if err != nil || len(cases) != 1 || !cases[0].Typed {
			t.Fatal(err, encode(cases))
		}
		r, reason := pair(ctx, roots, tt, []Input{cases[0].Input})
		if reason != "" || encode(r[0][0]) != encode(change.Before) || encode(r[1][0]) != encode(change.After) {
			t.Fatal(reason, encode(r))
		}
	}
}
