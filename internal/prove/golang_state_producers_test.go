package prove

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestGoProducerBehindBoundStates(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go unavailable")
	}
	const src = `package dialog
type state func() state
type session struct { value string; events,other chan string }
func (s *session) end() state { s.events <- "sent:"+s.value; return nil }
func (s *session) send() state { return s.end }
func (s *session) prepare() state { if s.value=="retry" {s.value="ok";return s.begin};return s.send }
func (s *session) begin() state {return s.prepare}
func (s *session) drive() {
 for next:=s.begin;next!=nil; { next=next() }
 close(s.events)
}
func (s *session) alternate() {
 defer close(s.events)
 for next:=s.begin;next!=nil;next=next(){}
}
func (s *session) ignore() state {
 _=func() state {return s.end}
 return nil
}
func (s *session) unused() {
 for next:=s.ignore;next!=nil;next=next(){}
 close(s.events)
}
`
	const api = `package dialog
import "io"
func emit(text string) chan string {
 s:=&session{value:text,events:make(chan string)}
 go s.drive()
 return s.events
}
func dispatch(input io.Reader) <-chan string {
 b,_:=io.ReadAll(input)
 x:=session{value:string(b),events:make(chan string)}
 go x.alternate()
 return x.events
}
func Public(text string) string {return <-emit(text)}
func WrongField() chan string {x:=&session{events:make(chan string)};go x.drive();return x.other}
func WrongObject() chan string {x:=&session{};y:=&session{};go x.drive();return y.events}
func WrongDriver() chan string {x:=&session{};go x.unused();return x.events}
type extra struct {events chan string}
func (s *extra) begin() state{return nil}
func (s *extra) drive(){ for next:=s.begin;next!=nil;next=next(){};close(s.events) }
func WrongReceiver() chan string {s:=&extra{};go s.drive();return s.events}
`
	roots := [2]string{t.TempDir(), t.TempDir()}
	for i, source := range []string{src, strings.Replace(src, "sent:", "posted:", 1)} {
		for file, text := range map[string]string{"events.go": source, "api.go": api} {
			if err := os.WriteFile(filepath.Join(roots[i], file), []byte(text), 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
	ctx, cleanup := withGoCache(context.Background())
	defer cleanup()
	ts, err := goTargets(ctx, roots[0], "events.go", []int{4})
	if err != nil {
		t.Fatal(err)
	}
	found := map[string]Target{}
	for _, tt := range ts {
		if strings.HasPrefix(tt.Name, "Wrong") {
			t.Fatalf("unrelated producer %s", tt.Name)
		}
		found[tt.Name] = tt
	}
	if found["Public"].Name == "" {
		t.Fatal("missing producer caller")
	}
	for _, name := range []string{"emit", "dispatch"} {
		tt := found[name]
		if tt.Path != "api.go" || len(tt.Inputs) == 0 || !tt.Inputs[0].Typed || tt.Inputs[0].Kwargs["$drain"] != true {
			t.Fatalf("no channel observation for %s", name)
		}
		tt.Inputs = tt.Inputs[:1]
		report := Report{Sources: map[string]int{}}
		cmp := comparison{Report: &report, ctx: ctx, roots: roots}
		cmp.batch(tt, &Coverage{Path: tt.Path, Function: name})
		if report.Compared != 1 || len(report.Changes) != 1 || report.Changes[0].Function != name {
			t.Fatal(encode(report))
		}
		c := report.Changes[0]
		if !strings.Contains(encode(c.Before.Value), "sent:a") || !strings.Contains(encode(c.After.Value), "posted:a") {
			t.Fatal(encode(c))
		}
		_, tok, _ := strings.Cut(c.Replay, "--replay ")
		cases, err := loadCases(Options{Replay: tok})
		if err != nil || len(cases) != 1 || !cases[0].Typed {
			t.Fatal(err, encode(cases))
		}
		r, reason := pair(ctx, roots, tt, []Input{cases[0].Input})
		if reason != "" || encode(r[0][0]) != encode(c.Before) || encode(r[1][0]) != encode(c.After) {
			t.Fatal(reason, encode(r))
		}
	}
}

func TestGoProducerBehindIndirectHelper(t *testing.T) {
	const src = `package batch
type phase func() phase
type stream struct { out chan int }
func (s *stream) scale(x int) int {return 3*x}
func (s *stream) step(x int) int {return s.scale(x)}
func (s *stream) value() int {return s.step(1)}
func (s *stream) finish() phase {s.out<-s.value();return nil}
func (s *stream) run() {
 for f:=s.finish;f!=nil;f=f(){}
 close(s.out)
}
func Collect() <-chan int {
 s:=&stream{out:make(chan int)}
 go s.run()
 return s.out
}
`
	// Even if many states share the edited helper, schedule the producer once.
	for _, crowded := range []bool{false, true} {
		root := t.TempDir()
		source := src
		if crowded {
			for c := 'A'; c <= 'Z'; c++ {
				source += "func (s *stream) phase" + string(c) + "() phase {s.out<-s.value();return nil}\n"
			}
		}
		if err := os.WriteFile(filepath.Join(root, "batch.go"), []byte(source), 0600); err != nil {
			t.Fatal(err)
		}
		targets, err := goTargets(context.Background(), root, "batch.go", []int{4})
		if err != nil {
			t.Fatal(err)
		}
		n := 0
		for _, tt := range targets {
			if tt.Name == "Collect" && len(tt.Inputs) > 0 && tt.Inputs[0].Kwargs["$drain"] == true {
				n++
			}
		}
		if n != 1 || len(targets) > 25 || targets[0].Name != "stream.scale" {
			t.Fatalf("crowded=%v, producer count=%d across %d targets", crowded, n, len(targets))
		}
	}
}
