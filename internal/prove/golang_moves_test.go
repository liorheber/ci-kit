package prove

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestGoMovedDeclarations(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip(err)
	}
	roots := [2]string{t.TempDir(), t.TempDir()}
	for i, root := range roots {
		for _, dir := range []string{"lib", "other"} {
			if err := os.Mkdir(filepath.Join(root, dir), 0700); err != nil {
				t.Fatal(err)
			}
			name := []string{"before.go", "after.go"}[i]
			pkg := "lib"
			if dir == "other" && i == 1 {
				pkg = "different"
			}
			source := "package " + pkg + "\ntype box struct{}\nfunc (box) Read(x int) int {return x + " + []string{"1", "2"}[i] + "}\nfunc " + []string{"Removed", "Added"}[i] + "()int{return 1}\n"
			if err := os.WriteFile(filepath.Join(root, dir, name), []byte(source), 0600); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(root, dir, "unrelated.go"), []byte("package "+pkg+"\n"), 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
	ctx, cleanup := withGoCache(context.Background())
	defer cleanup()
	target := Target{Path: "lib/before.go", Name: "box.Read"}
	call := Input{Args: []any{map[string]any{}, 7}, Source: "contract"}
	for _, tc := range []struct{ path, name, want string }{
		{"lib/before.go", "box.Read", ""},
		{"lib/after.go", "box.Read", "base_declaration_unavailable"},
		{"lib/before.go", "Removed", "head_declaration_unavailable"},
		{"lib/after.go", "Added", "base_declaration_unavailable"},
		{"other/before.go", "box.Read", "head_declaration_unavailable"},
		{"lib/unrelated.go", "box.Read", "base_declaration_unavailable"},
		{"lib/not-there.go", "box.Read", "base_declaration_unavailable"},
		{"lib/../lib/before.go", "box.Read", "base_declaration_unavailable"},
		{"lib/before.go", "other.Read", "base_declaration_unavailable"},
	} {
		_, reason := pair(ctx, roots, Target{Path: tc.path, Name: tc.name}, []Input{call})
		if reason != tc.want {
			t.Fatalf("%+v: %q", tc, reason)
		}
	}
	if _, err := goRun(ctx, roots[1], target, []Input{call}); !errors.Is(err, errGoDeclaration) {
		t.Fatal("loose standalone declaration lookup", err)
	}
	report := Report{Sources: map[string]int{}}
	for side, path := range []string{"lib/before.go", "lib/after.go"} {
		e := Edit{Path: path, BaseStart: 3, HeadStart: 3, BaseCount: 1 - side, HeadCount: side}
		discovered := 0
		if err := report.discover(ctx, []Edit{e}, roots, path, func(tgt Target) {
			if tgt.Name != target.Name || tgt.Path != target.Path {
				t.Errorf("wrong binding %s", encode(tgt))
			}
			discovered++
		}); err != nil || discovered != 1 {
			t.Fatal(err, discovered, report.Skipped)
		}
	}
	cmp := comparison{Report: &report, ctx: ctx, roots: roots}
	target.Inputs = []Input{call}
	cmp.batch(target, &Coverage{Path: target.Path, Function: target.Name})
	if len(report.Changes) != 1 || len(report.Skipped) != 0 {
		t.Fatal(encode(report))
	}
	c := report.Changes[0]
	if encode(c.Before.Value) != "8" || encode(c.After.Value) != "9" {
		t.Fatal(encode(c))
	}
	_, tok, _ := strings.Cut(c.Replay, "--replay ")
	cases, err := loadCases(Options{Replay: tok})
	if err != nil || len(cases) != 1 {
		t.Fatal(err)
	}
	for _, path := range []string{"lib/before.go", "lib/after.go"} {
		target.Path = path
		replayed, reason := pair(ctx, roots, target, []Input{cases[0].Input})
		if reason != "" || encode(replayed[0][0]) != encode(c.Before) || encode(replayed[1][0]) != encode(c.After) {
			t.Fatal(reason, encode(replayed))
		}
	}
}
