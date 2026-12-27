package prove

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestGoWriterReceiver(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go unavailable")
	}
	root := t.TempDir()
	for path, src := range map[string]string{
		"create.go": `package sample
import ("bufio"; stream "io")
type Writer struct { Prefix string; b *bufio.Writer }
func NewWriter(w stream.Writer) *Writer { return &Writer{b:bufio.NewWriter(w)} }
func newPrivate(w stream.Writer) *Writer { panic("private") }
func NewReader(r stream.Reader) *Writer { panic("reader") }
func NewOther(w stream.Writer) *int { panic("other") }
func NewFault(w stream.Writer) *Writer { panic("constructor") }
func NewNil(w stream.Writer) *Writer { return nil }
`,
		"writer.go": `package sample
import "errors"
func (w *Writer) Write(s string) int {
	if w.b == nil { return len(w.Prefix) }
	if s == "panic" { panic("method") }
	w.Prefix = s
	return write(w, s)
}
func write(w *Writer, s string) int { w.b.WriteString(s); return 1 }
func (w *Writer) Flush() error {
	if w.Prefix == "err" { return errors.New("flush failed") }
	if w.Prefix == "bad" { panic("flush") }
	return w.b.Flush()
}
`,
	} {
		if err := os.WriteFile(filepath.Join(root, path), []byte(src), 0600); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cleanup := withGoCache(context.Background())
	defer cleanup()
	targets, err := goTargets(ctx, root, "writer.go", []int{4})
	if err != nil || len(targets) != 1 || targets[0].Name != "Writer.Write" {
		t.Fatalf("targets %v %s", err, encode(targets))
	}
	target := targets[0]
	seen := map[string]bool{}
	for _, in := range target.Inputs {
		key, _ := in.Kwargs["$writer"].(string)
		if key != "" && key != "NewWriter" && key != "NewFault" && key != "NewNil" {
			t.Fatalf("ineligible constructor %s", key)
		}
		if key == "" || encode(in.Args) == `["a"]` {
			seen[key] = true
		}
	}
	if !seen["NewWriter"] || !seen[""] || len(target.Inputs) > 96 {
		t.Fatalf("writer or plain inputs missing: %v", seen)
	}
	writer := func(ctor, arg string) Input {
		return Input{Args: []any{arg}, Kwargs: map[string]any{"$writer": ctor}}
	}
	inputs := []Input{
		writer("NewWriter", "a"), writer("NewWriter", "b"),
		writer("NewWriter", "err"), writer("NewWriter", "bad"),
		writer("NewWriter", "panic"), writer("NewFault", "a"),
		{Args: []any{map[string]string{"Prefix": "abc"}, "a"}},
		writer("NewReader", "a"), writer("newPrivate", "a"), writer("NewOther", "a"), writer("NewNil", "a"), writer("NewMissing", "a"),
	}
	out, err := goRun(ctx, root, target, inputs)
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range []string{`{"writer":"YQ=="}`, `{"writer":"Yg=="}`} {
		if got := out[i]; got.Kind != "return" || encode(got.Value) != "1" || encode(got.After) != want {
			t.Fatalf("write %s", encode(got))
		}
	}
	if !strings.Contains(encode(out[2].After), "flush failed") {
		t.Fatalf("flush error lost %s", encode(out[2]))
	}
	for i, want := range []string{"flush", "method", "constructor"} {
		if got := out[3+i]; got.Kind != "throw" || !strings.Contains(encode(got.Value), want) {
			t.Errorf("panic %s: %s", want, encode(got))
		}
	}
	if got := encode(out[6]); got != `{"kind":"return","value":3}` {
		t.Errorf("plain receiver %s", got)
	}
	for i, got := range out[7:] {
		if got.Kind != "unsupported" || got.Value != "go_receiver" {
			t.Errorf("invalid constructor %s: %s", encode(inputs[7+i]), encode(got))
		}
	}
	_, token, _ := strings.Cut(replay("base", "head", target, inputs[0]), "--replay ")
	cases, err := loadCases(Options{Replay: token})
	if err != nil || len(cases) != 1 {
		t.Fatalf("replay cases: %v", err)
	}
	replayed, err := goRun(ctx, root, Target{Path: cases[0].Path, Name: cases[0].Function}, []Input{cases[0].Input})
	if err != nil || encode(replayed) != encode(out[:1]) {
		t.Fatalf("replay: %v %s", err, encode(replayed))
	}
}
