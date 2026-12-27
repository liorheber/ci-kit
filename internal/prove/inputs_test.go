package prove

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestProveLocalBindings(t *testing.T) {
	root := t.TempDir()
	src := `package example
func test() {
   const first = "value"
   x := 12345
   sample(x, first)
   y := 7
   y++
   sample(y, first)
}`
	if err := os.WriteFile(filepath.Join(root, "example_test.go"), []byte(src), 0600); err != nil {
		t.Fatal(err)
	}
	examples := goTestInputs(root, "example")["sample"]
	if len(examples) != 1 || encode(examples[0].Args) != `[12345,"value"]` {
		t.Fatal(examples)
	}
}

func TestProveRootsAndDuplicates(t *testing.T) {
	root := t.TempDir()
	outcomes := []Outcome{{Kind: "return", Value: map[string]any{"path": root + "/a"}, After: []any{root, "unrelated/tmp/path"}}}
	normalizeRoots(root, outcomes)
	if outcomes[0].Value.(map[string]any)["path"] != "<checkout>/a" || outcomes[0].After.([]any)[1] != "unrelated/tmp/path" {
		t.Fatal(outcomes)
	}
	report := Report{}
	calls := report.unique(Target{"a.py", "f", []Input{{Args: []any{123}, Source: "recorded"}, {Args: []any{123}, Kwargs: map[string]any{}}}}, 2)
	if len(calls) != 1 || calls[0].Source != "recorded" {
		t.Fatal(calls)
	}
}

func TestProveBufferBound(t *testing.T) {
	b := &limitedBuffer{limit: 100}
	if _, err := io.Copy(b, io.LimitReader(strings.NewReader(strings.Repeat("x", 101)), 101)); err == nil || b.buf.Len() > 100 {
		t.Fatal("stdout read bypassed limit")
	}
}

func TestProveProcessCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := runProcess(ctx, t.TempDir(), nil, "git", "version"); err == nil {
		t.Fatal("canceled command ran")
	}
}
