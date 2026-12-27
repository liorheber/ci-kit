package prove

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestGoStreamAndConstructorBindings(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go unavailable")
	}
	root := t.TempDir()
	const src = `package sample
import ("io"; "errors")
type Source interface {io.Reader; io.Closer}
type Extra interface {io.Reader; ResetAll()}
func Consume(r Source) { b := make([]byte, 1); r.Read(b); r.Close() }
func Seek(r io.ReadSeekCloser) { r.Seek(2, io.SeekStart); r.Close() }
func Append(w io.StringWriter) { w.WriteString("x") }
func Require(e Extra) {}
func Echo(x any) any { return x }
type Box struct { s string }
func NewBox(s string) (*Box,error) {
	switch s {
	case "bad": return nil,errors.New("bad")
	case "nil": return nil,nil
	case "panic": panic("setup")
	}
	return &Box{s},nil
}
func (b *Box) Get() string { return b.s }
func (b *Box) Put(s string) { b.s += s }
`
	if err := os.WriteFile(filepath.Join(root, "stream.go"), []byte(src), 0600); err != nil {
		t.Fatal(err)
	}
	var calls []Input
	for _, name := range []string{"Consume", "Seek", "Append", "Require", "Echo"} {
		calls = append(calls, Input{Step: name, Args: []any{"abc"}})
	}
	for _, arg := range []any{[]any{"ok"}, []any{"bad"}, []any{"nil"}, []any{"panic"}, []any{nil}, []any{}, []any{1}, nil, "ok"} {
		calls = append(calls, Input{Step: "Box.Put", Args: []any{arg, "!"}, Kwargs: map[string]any{"$new": "NewBox", "$observe": "Get"}})
	}
	out, err := goRun(context.Background(), root, Target{Path: "stream.go", Name: "Consume"}, calls)
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range []string{
		`{"args":[{"bytes":"YmM=","closes":1}]}`,
		`{"args":[{"closes":1,"position":2}]}`,
		`{"args":[{"bytes":"YWJjeA==","closes":0}]}`,
	} {
		if out[i].Kind != "return" || encode(out[i].After) != want {
			t.Errorf("stream %s: %s", calls[i].Step, encode(out[i]))
		}
	}
	if out[3].Kind != "unsupported" || out[3].Value != "go_argument" || out[4].Value != "abc" || encode(out[5].After) != `{"observed":"ok!"}` {
		t.Fatal(encode(out))
	}
	for _, result := range out[6:] {
		if result.Kind != "unsupported" || result.Value != "go_receiver" {
			t.Errorf("invalid setup: %s", encode(result))
		}
	}
}
