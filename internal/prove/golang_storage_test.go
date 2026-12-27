package prove

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestGoConstructorStorage(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go unavailable")
	}
	const src = `package booking
type queue struct { items *[]string }
func newQueue(label string, dst *[]string) *queue { *dst=[]string{label};return &queue{dst} }
func (q *queue) Add(item string) error { *q.items=append(*q.items, "new:"+item);return nil }
func (q *queue) Reset() { *q.items=nil }
func (q *queue) Count() int { return len(*q.items) }
type rank struct { order []int }
func NewRank(order []int) *rank {return &rank{order}}
func (r *rank) Shift() {r.order[0]++}
type Counter struct { value *int }
func NewCounter(x *int) *Counter {return &Counter{x}}
func (c *Counter) Bump() {*c.value++}
`
	roots := [2]string{t.TempDir(), t.TempDir()}
	for i, code := range []string{src, strings.Replace(src, "new:", "added:", 1)} {
		if err := os.WriteFile(filepath.Join(roots[i], "booking.go"), []byte(code), 0600); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cleanup := withGoCache(context.Background())
	defer cleanup()
	ts, err := goTargets(ctx, roots[0], "booking.go", []int{4, 5, 6, 9, 12})
	if err != nil || len(ts) != 5 {
		t.Fatal(err, len(ts))
	}
	for i, target := range ts {
		if len(target.Inputs) == 0 || target.Inputs[0].Kwargs["$new"] == nil {
			t.Fatal(target.Name)
		}
		in := target.Inputs[0]
		out, reason := pair(ctx, roots, target, []Input{in})
		if reason != "" || out[0][0].Kind != "return" || out[1][0].Kind != "return" {
			t.Fatal(target.Name, reason, encode(out))
		}
		actual := encode(out[0][0].After)
		switch i {
		case 0:
			if !strings.Contains(actual, `"constructor_args":{"1":`) || !strings.Contains(actual, `"new:a"`) || !strings.Contains(encode(out[1][0].After), `"added:a"`) {
				t.Fatal(actual)
			}
			target.Inputs = []Input{in}
			report := Report{Sources: map[string]int{}}
			run := comparison{Report: &report, ctx: ctx, roots: roots}
			run.batch(target, &Coverage{Path: target.Path, Function: target.Name})
			if report.Compared != 1 || len(report.Changes) != 1 {
				t.Fatal(encode(report))
			}
			_, token, _ := strings.Cut(report.Changes[0].Replay, "--replay ")
			cases, err := loadCases(Options{Replay: token})
			if err != nil || len(cases) != 1 {
				t.Fatal(err)
			}
			fresh, reason := pair(ctx, roots, target, []Input{cases[0].Input})
			if reason != "" || encode(out) != encode(fresh) {
				t.Fatal(reason, encode(fresh))
			}
		case 1:
			if !strings.Contains(actual, `"value":null`) {
				t.Fatal(actual)
			}
		case 2:
			// The factory wrote to the destination. Count did not.
			if actual != "null" {
				t.Fatal(actual)
			}
		default:
			if !strings.Contains(actual, `"constructor_args":{"0":`) || !strings.Contains(actual, `"value":2`) {
				t.Fatal(actual)
			}
		}
	}
	bad := Input{Args: []any{[]any{nil}}, Kwargs: map[string]any{"$new": "NewCounter"}}
	out, err := goRun(ctx, roots[0], ts[4], []Input{bad})
	if err != nil || out[0].Kind != "unsupported" || out[0].Value != "go_receiver" {
		t.Fatal(err, encode(out))
	}
}

func TestGoStandardConstructorTypes(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go unavailable")
	}
	const src = `package events
import (ip "net"; clock "time"; "errors")
type archive struct { dst *[]ip.IP }
func newArchive(initial []ip.IP, dst *[]ip.IP) *archive { *dst=initial;return &archive{dst} }
func (x *archive) Append(address string) error {
 value:=ip.ParseIP(address)
 if value==nil{return errors.New("invalid address")}
 *x.dst=append(*x.dst,value)
 return nil
}
type plan struct { waits *[]clock.Duration }
func NewPlan(first []clock.Duration, out *[]clock.Duration) *plan { *out=first;return &plan{out} }
func (p *plan) Extend(durations []string) error {
 for _, s:=range durations { d,err:=clock.ParseDuration(s); if err!=nil{return err}; *p.waits=append(*p.waits,d) }
 return nil
}
func Accept(address string) bool {return ip.ParseIP(address)!=nil}
type pretend struct{}
func (pretend) ParseIP(string) bool{return false}
func Shadow(value string) bool {ip:=pretend{};return ip.ParseIP(value)}
`
	roots := [2]string{t.TempDir(), t.TempDir()}
	for i, source := range []string{src, strings.NewReplacer("append(*x.dst,value)", "append(*x.dst,value,value)", "append(*p.waits,d)", "append(*p.waits,d*2)").Replace(src)} {
		if err := os.WriteFile(filepath.Join(roots[i], "events.go"), []byte(source), 0600); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cleanup := withGoCache(context.Background())
	defer cleanup()
	ts, err := goTargets(ctx, roots[0], "events.go", []int{5, 13, 17, 20})
	if err != nil || len(ts) != 4 {
		t.Fatal(err, len(ts))
	}
	for i, tc := range []struct{ ctor, text string }{{"newArchive", "2001:db8::1"}, {"NewPlan", "1s"}} {
		tt := ts[i]
		var in Input
		for _, x := range tt.Inputs {
			if x.Kwargs["$new"] == tc.ctor && strings.Contains(encode(x.Args[1]), tc.text) {
				in = x
				break
			}
		}
		if len(in.Args) == 0 {
			t.Fatal("no constructor and valid textual input for", tt.Name)
		}
		out, reason := pair(ctx, roots, tt, []Input{in})
		if reason != "" || out[0][0].Kind != "return" || out[1][0].Kind != "return" || encode(out[0][0]) == encode(out[1][0]) || !strings.Contains(encode(out[0][0].After), "constructor_args") {
			t.Fatal(reason, encode(out))
		}
	}
	if !strings.Contains(encode(ts[2].Inputs), "2001:db8::1") || strings.Contains(encode(ts[3].Inputs), "2001:db8::1") {
		t.Fatal("file-level import resolution ignored a shadow")
	}
}

func TestGoStandardConstructorKeepsExistingSetups(t *testing.T) {
	root := t.TempDir()
	const source = `package sample
import "time"
type queue struct { delay time.Duration }
func NewQueue(delay time.Duration) *queue { return &queue{delay} }
func newQueue() *queue { return &queue{} }
func (q *queue) Read() int {return int(q.delay)}
type events struct { delay time.Duration }
func NewEvents(delay time.Duration) *events { return &events{delay} }
func (x *events) first() int { return int(x.delay) }
func (x *events) second() int {return x.first()}
func (x *events) third() int {return x.second()}
func (x *events) fourth() int {return x.third()}
func Inspect() int { x:=events{};return x.fourth() }
`
	if err := os.WriteFile(filepath.Join(root, "observe.go"), []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	targets, err := goTargets(context.Background(), root, "observe.go", []int{6, 9})
	if err != nil || len(targets) != 6 || targets[0].Inputs[0].Kwargs["$new"] != "newQueue" || targets[1].Inputs[0].Kwargs["$new"] != "NewEvents" || targets[5].Name != "Inspect" {
		t.Fatal(err, len(targets))
	}
}
