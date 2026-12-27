package prove

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestGoStreamReceivers(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go unavailable")
	}
	const src = `package journal
import (web "net/http"; "bytes"; stream "io"; "strings")
type relay struct { web.ResponseWriter; audit stream.Writer; Count int; private string }
func (c *relay) Send(message string) {
 c.Header().Set("X-Journal","before")
 c.WriteHeader(202)
 c.Header().Set("X-Journal","late")
 c.Write([]byte(message)); c.audit.Write([]byte("log")); c.Count++; c.private = "private"
}
type archive struct {request *web.Request; body *bytes.Buffer}
func (x archive) Store() { x.body.WriteString(x.request.URL.Path) }
type spec struct {src *strings.Reader; dst stream.Writer}
func (s *spec) Pump() { stream.Copy(s.dst,s.src) }
type generic[T any] struct {dst stream.Writer; Value T}
type other struct {dst int}
func (s *other) Pump() {}
func NoReceiver() {}
type queue struct {out stream.Writer}
func NewQueue() *queue {return &queue{out:stream.Discard}}
func (q *queue) Send() int {n,_:=q.out.Write([]byte("a")); return n}
`
	roots := [2]string{t.TempDir(), t.TempDir()}
	for i, code := range []string{src, strings.Replace(src, `[]byte("log")`, `[]byte("tag")`, 1)} {
		if err := os.WriteFile(filepath.Join(roots[i], "journal.go"), []byte(code), 0600); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cleanup := withGoCache(context.Background())
	defer cleanup()
	targets, err := goTargets(ctx, roots[0], "journal.go", []int{4, 11, 13, 16, 20})
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]Target{}
	for _, target := range targets {
		byName[target.Name] = target
	}
	first := func(name string) Input {
		t.Helper()
		cases := byName[name].Inputs
		if len(cases) == 0 || len(cases) > 96 {
			t.Fatalf("inputs for %s: %d", name, len(cases))
		}
		return cases[0]
	}
	r := first("relay.Send")
	if !r.Typed || encode(r.Args) != `["a"]` || encode(r.Kwargs) != `{"$streams":{"ResponseWriter":"net/http.ResponseWriter","audit":"io.Writer"}}` {
		t.Fatal(encode(r))
	}
	if first("queue.Send").Kwargs["$new"] != "NewQueue" || first("other.Pump").Typed {
		t.Fatal("unexpected stream setup")
	}
	target := byName["relay.Send"]
	target.Inputs = []Input{r}
	report := Report{Sources: map[string]int{}}
	cmp := comparison{Report: &report, ctx: ctx, roots: roots}
	cmp.batch(target, &Coverage{Path: target.Path, Function: target.Name})
	if len(report.Changes) != 1 {
		t.Fatalf("missing confirmed change %s", encode(report))
	}
	c := report.Changes[0]
	got := encode(c.Before.After)
	for _, fragment := range []string{`"body":"a"`, `"status":202`, `"X-Journal":["before"]`, `"audit":{"bytes":"bG9n"}`, `"Count":1`} {
		if !strings.Contains(got, fragment) {
			t.Errorf("missing %s in %s", fragment, got)
		}
	}
	if strings.Contains(got, "late") || strings.Contains(got, "private") || !strings.Contains(encode(c.After.After), `"audit":{"bytes":"dGFn"}`) {
		t.Fatalf("incorrect sink state: %s", encode(c))
	}
	_, token, _ := strings.Cut(c.Replay, "--replay ")
	cases, err := loadCases(Options{Replay: token})
	if err != nil || len(cases) != 1 || !cases[0].Typed {
		t.Fatal(err, encode(cases))
	}
	replay, reason := pair(ctx, roots, target, []Input{cases[0].Input})
	if reason != "" || encode(replay[0][0]) != encode(c.Before) || encode(replay[1][0]) != encode(c.After) {
		t.Fatal(reason, encode(replay))
	}

	archive, pump := first("archive.Store"), first("spec.Pump")
	archive.Step, pump.Step = "archive.Store", "spec.Pump"
	invalid := r
	invalid.Typed = false
	inputs := []Input{archive, pump, invalid}
	for _, spec := range []any{nil, true, map[string]string{"audit": "io.Writer"},
		map[string]string{"audit": "io.Reader", "ResponseWriter": "net/http.ResponseWriter"},
		map[string]string{"audit": "io.Writer", "ResponseWriter": "net/http.ResponseWriter", "private": "io.Writer"}} {
		inputs = append(inputs, Input{Typed: true, Args: r.Args, Kwargs: map[string]any{"$streams": spec}})
	}
	for _, step := range []string{"other.Pump", "NoReceiver", "spec.Pump"} {
		inputs = append(inputs, Input{Step: step, Typed: true, Args: []any{}, Kwargs: r.Kwargs})
	}
	results, err := goRun(ctx, roots[0], target, inputs)
	if err != nil || !strings.Contains(encode(results[0].After), `"body":{"bytes":"Lw=="}`) ||
		!strings.Contains(encode(results[1].After), `"src":{"position":1}`) || !strings.Contains(encode(results[1].After), `"dst":{"bytes":"YQ=="}`) {
		t.Fatal(err, encode(results))
	}
	for _, out := range results[2:] {
		if out.Kind != "unsupported" || out.Value != "go_receiver" {
			t.Errorf("unexpected setup: %s", encode(out))
		}
	}
}
