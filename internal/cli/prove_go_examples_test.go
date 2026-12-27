package cli

import (
	"os/exec"
	"reflect"
	"strings"
	"testing"

	"github.com/liorheber/ci-kit/internal/exitcode"
)

func TestProveGoConstructorExampleReplay(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go unavailable")
	}
	dir := t.TempDir()
	initGitRepo(t, dir)
	write(t, dir, "go.mod", "module example.org/library\n\ngo 1.22\n")
	write(t, dir, "store/example_test.go", `package store_test
import subject "example.org/library/store"
func init() { panic("tests must not run") }
func example() { _ = subject.NewReader("ticket-").Read("417") }
`)
	const src = `package store
type Reader struct { prefix string }
func NewReader(prefix string) *Reader { return &Reader{prefix} }
func (r *Reader) Read(key string) string {
	if r.prefix + key == "ticket-417" { return "old" }
	return "other"
}
`
	for _, version := range []string{"old", "new"} {
		write(t, dir, "store/store.go", strings.Replace(src, "old", version, 1))
		git(t, dir, "add", "go.mod", "store")
		git(t, dir, "commit", "-m", version)
	}
	r := proveResult(t, dir, exitcode.Findings, "--base", "HEAD^", "--trust", "--max-inputs", "1")
	if r.Sources["test"] != 1 || len(r.Changes) != 1 {
		t.Fatalf("expected a sibling test example: %+v", r)
	}
	c := r.Changes[0]
	if c.Function != "Reader.Read" || c.Input.Source != "test" || c.Input.Kwargs["$new"] != "NewReader" ||
		!reflect.DeepEqual(c.Input.Args, []any{[]any{"ticket-"}, "417"}) || c.Before.Value != "old" || c.After.Value != "new" ||
		!strings.HasPrefix(c.Replay, "ci-kit prove ") {
		t.Fatalf("unexpected call: %+v", c)
	}
	again := proveResult(t, dir, exitcode.Findings, strings.Fields(c.Replay)[2:]...)
	if again.Compared != 1 || len(again.Changes) != 1 || again.Changes[0].Replay != c.Replay ||
		!reflect.DeepEqual(again.Changes[0].Before, c.Before) || !reflect.DeepEqual(again.Changes[0].After, c.After) {
		t.Fatalf("constructor call did not replay: %+v", again)
	}
}
