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
	examples := (&goPackage{name: "example"}).goTestInputs(root, "")["sample"]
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
	calls := report.unique(Target{Path: "a.py", Name: "f", Inputs: []Input{{Args: []any{123}, Source: "recorded"}, {Args: []any{123}, Kwargs: map[string]any{}}}}, 2)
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

func TestTextVariants(t *testing.T) {
	for seed, want := range map[string]string{"1.50 kg": "-1.50 kg", ".75%": "-.75%", "SKU": "SKU2", "URL": "URLWord"} {
		found := false
		seen := map[any]bool{seed: true}
		for _, sample := range textVariants(seed) {
			if seen[sample] {
				t.Fatal("redundant probe", sample)
			}
			seen[sample] = true
			if sample == want {
				found = true
			}
		}
		if !found {
			t.Errorf("%s missing from variants of %s", want, seed)
		}
	}
}

func TestRuntimeDiagnosticCategories(t *testing.T) {
	for msg, expected := range map[string]string{"Cannot find module 'from-project'": "base_module_unavailable", "ModuleNotFoundError: No module named project": "base_module_unavailable", "go: module lookup disabled by GOPROXY=off": "base_module_unavailable", "SyntaxError: invalid syntax": "base_syntax_or_loader", "some raw text": "base_execution_failed"} {
		var tail diagnosticTail
		for _, part := range []string{strings.Repeat("a", 10000), msg} {
			if n, err := tail.Write([]byte(part)); n != len(part) || err != nil || len(tail) > 8192 {
				t.Fatal("unbounded stderr capture")
			}
		}
		if got := failureReason(0, tail.classify(), "execution_failed"); got != expected {
			t.Fatalf("got %s want %s", got, expected)
		}
	}
}

func TestProposalsKeepUnreviewedCallsPlain(t *testing.T) {
	root := t.TempDir()
	for _, value := range []string{
		"",
		`{"path":"a.py","function":"f","args":["password\u003dprivate-value"]}`,
		`{"path":"a.py","function":"f","args":[{"password\u003dprivate-value":1}]}`,
		`{"path":"a.py","function":"f","args":[],"source":"chosen"}`,
		`{"path":"a.py","function":"f","args":[],"typed":true}`,
		`{"path":"a.py","function":"f","args":[],"args":[4]}`,
		`{"path":"a.py","function":"f","args":[],"setup":[{"function":"init","args":[]}]}`,
		`{"path":"a.py","function":"f","args":[],"observe":{"property":"item"}}`,
		`{"path":"a.go","function":"f","args":[],"kwargs":{"extra":true}}`,
		`{"path":"a.py","function":"f","args":[],"secret":"private-value"}`,
	} {
		if err := os.WriteFile(filepath.Join(root, "cases"), []byte(value), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := loadCases(Options{Cwd: root, Proposals: "cases"}); err == nil || strings.Contains(err.Error(), "private-value") {
			t.Fatal(err, value)
		}
	}
	for _, opts := range []Options{{Proposals: "cases", Replay: "x"}, {Proposals: "cases", Sequence: true}} {
		if _, err := loadCases(opts); err == nil || !strings.Contains(err.Error(), "cannot be combined") {
			t.Fatal(err)
		}
	}
}
