package prove

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestGoEventRecorders(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go unavailable")
	}
	const api = `package news
import (clock "time"; web "net/http")
type Catalog interface { Open(string, int) Section }
type Section interface { Save(data []byte); Delay(clock.Duration); Meta(any); Close() }
type Endpoint interface { Accept(*web.Request) Section }
type Notifier interface { Notice(a,b string) }
type LocalOnly interface { hidden(int) }
type hidden interface { Event(int) }
type Nested interface { Open() Catalog }
type Chain interface { Next() Chain }
type Failed interface { FailNow() }
type Embedded interface { Notifier }
type Matcher interface { Check(string) bool }
type Generic[T any] interface { Notify(T) }
type Unknown interface { Notify(chan int) }
type Taken interface { Emit() }
var ciKitRecorder_Taken int
`
	const source = `package news
import ("net/http"; "strings")
func Write(c Catalog) {
 s := c.Open("local",4)
 data := []byte("cat")
 s.Save(data)
 data[0]='r'
 s.Delay(15)
 s.Meta(5)
 s.Close()
}
func Route(e Endpoint) http.Handler {
 return http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
  e.Accept(r).Save([]byte(r.URL.Path))
  r.Header.Set("X-Later","yes")
  w.WriteHeader(201)
 })
}
func Overflow(s Section) { for i:=0;i<33;i++{ s.Close() } }
func Large(s Section) { s.Meta(strings.Repeat("a",17000)) }
func Opaque(s Section) { s.Meta(make(chan int)) }
func Echo(x any) any {return x}
func Notify(n Notifier) { n.Notice("a","b") }
func Stop(f Failed) { f.FailNow() }
func Empty(e Endpoint) { e.Accept(&http.Request{}) }
`
	roots := [2]string{t.TempDir(), t.TempDir()}
	for i, text := range []string{source, strings.Replace(source, `"cat"`, `"bat"`, 1)} {
		for path, code := range map[string]string{"api.go": api, "news.go": text} {
			if err := os.WriteFile(filepath.Join(roots[i], path), []byte(code), 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
	ctx, cleanup := withGoCache(context.Background())
	defer cleanup()
	p, err := readGoPackage(ctx, roots[0])
	if err != nil {
		t.Fatal(err)
	}
	if len(p.recorders) != 4 {
		t.Fatalf("unexpected adapters: %v", p.recorders)
	}
	ts, err := goTargets(ctx, roots[0], "news.go", []int{3, 12, 19, 23})
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]Target{}
	for _, tt := range ts {
		byName[tt.Name] = tt
	}
	in := func(name string) Input {
		t.Helper()
		x := byName[name]
		if len(x.Inputs) == 0 || !x.Inputs[0].Typed {
			t.Fatalf("missing input for %s", name)
		}
		c := x.Inputs[0]
		c.Step = name
		return c
	}
	target := byName["Write"]
	if first := in("Write"); encode(first.Args) != `[{"$interface":"Catalog"}]` {
		t.Fatal(encode(first))
	}
	target.Inputs = target.Inputs[:1]
	report := Report{Sources: map[string]int{}}
	cmp := comparison{Report: &report, ctx: ctx, roots: roots}
	cmp.batch(target, &Coverage{Path: target.Path, Function: target.Name})
	if len(report.Changes) != 1 {
		t.Fatal(encode(report))
	}
	c := report.Changes[0]
	const want = `{"args":[{"calls":[["Catalog.Open","local",4],["Section.Save","Y2F0"],["Section.Delay",15],["Section.Meta",{"$reflect":"int","value":5}],["Section.Close"]]}]}`
	if encode(c.Before.After) != want || encode(c.After.After) != strings.Replace(want, "Y2F0", "YmF0", 1) {
		t.Fatal(encode(c))
	}
	_, tok, _ := strings.Cut(c.Replay, "--replay ")
	cases, err := loadCases(Options{Replay: tok})
	if err != nil || len(cases) != 1 || !cases[0].Typed {
		t.Fatal(err, encode(cases))
	}
	got, reason := pair(ctx, roots, target, []Input{cases[0].Input})
	if reason != "" || encode(got[0][0]) != encode(c.Before) || encode(got[1][0]) != encode(c.After) {
		t.Fatal(reason, encode(got))
	}
	result, err := goRun(ctx, roots[0], target, []Input{{Step: "Empty", Typed: true, Args: in("Route").Args}})
	if err != nil || result[0].Kind != "return" || !strings.Contains(encode(result[0].After), `"url":null`) {
		t.Fatal(err, encode(result))
	}
	plain, echo := in("Write"), in("Write")
	plain.Typed = false
	echo.Step = "Echo"
	calls := []Input{in("Route"), in("Notify"), echo, plain,
		{Step: "Stop", Typed: true, Args: []any{map[string]any{"$interface": "Failed"}}},
	}
	for _, arg := range []any{map[string]any{"$interface": true}, map[string]any{"$interface": "Catalog", "extra": 1}, map[string]any{"$interface": "Section"}} {
		calls = append(calls, Input{Typed: true, Args: []any{arg}})
	}
	for _, name := range []string{"Overflow", "Opaque", "Large"} {
		c := in("Overflow")
		c.Step = name
		calls = append(calls, c)
	}
	out, err := goRun(ctx, roots[0], target, calls)
	if err != nil {
		t.Fatal(err)
	}
	if v := encode(out[0]); !strings.Contains(v, `"status":201`) || !strings.Contains(v, `"Endpoint.Accept",{"header":{}`) || strings.Contains(v, "X-Later") {
		t.Fatal(v)
	}
	if encode(out[1].After) != `{"args":[{"calls":[["Notifier.Notice","a","b"]]}]}` || encode(out[2].Value) != encode(plain.Args[0]) {
		t.Fatal(encode(out[:3]))
	}
	for i, v := range out[3:] {
		want := "go_argument"
		if i >= 5 {
			want = "go_snapshot"
		}
		if v.Kind != "unsupported" || v.Value != want {
			t.Errorf("call %d: %s", i, encode(v))
		}
	}
}
