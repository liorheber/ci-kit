package cli

import (
	"os/exec"
	"reflect"
	"strings"
	"testing"

	"github.com/liorheber/ci-kit/internal/exitcode"
)

func TestProveGoOptionsReplay(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go unavailable")
	}
	dir := t.TempDir()
	initGitRepo(t, dir)
	write(t, dir, "go.mod", "module example.org/store\n\ngo 1.22\n")
	write(t, dir, "sample_test.go", `package store_test
import s "example.org/store"
func example() {
	s.New(&s.Options{Limit:s.Limit{Max:712}}).Full(712)
}
`)
	const src = `package store
type Limit struct { Max int }
type Options struct { Limit Limit }
type Box struct { limit int }
func New(o *Options) *Box {return &Box{o.Limit.Max}}
func (b *Box) Full(n int) bool {return n >= b.limit}
`
	for _, op := range []string{">=", ">"} {
		write(t, dir, "box.go", strings.Replace(src, ">=", op, 1))
		git(t, dir, "add", "go.mod", "sample_test.go", "box.go")
		git(t, dir, "commit", "-m", op)
	}
	r := proveResult(t, dir, exitcode.Findings, "--base", "HEAD^", "--trust", "--max-inputs", "1")
	if len(r.Changes) != 1 || r.Sources["test"] != 1 {
		t.Fatalf("missing change: %+v", r)
	}
	c := r.Changes[0]
	want := []any{[]any{map[string]any{"Limit": map[string]any{"Max": 712.0}}}, 712.0}
	if c.Function != "Box.Full" || c.Input.Kwargs["$new"] != "New" || !reflect.DeepEqual(c.Input.Args, want) ||
		c.Before.Value != true || c.After.Value != false || !strings.HasPrefix(c.Replay, "ci-kit prove ") {
		t.Fatalf("wrong options call: %+v", c)
	}
	again := proveResult(t, dir, exitcode.Findings, strings.Fields(c.Replay)[2:]...)
	if len(again.Changes) != 1 || again.Compared != 1 || again.Changes[0].Replay != c.Replay ||
		!reflect.DeepEqual(again.Changes[0].Before, c.Before) || !reflect.DeepEqual(again.Changes[0].After, c.After) {
		t.Fatalf("options call did not replay: %+v", again)
	}
}
