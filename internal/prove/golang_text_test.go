package prove

import (
	"context"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestGoPatternSubjects(t *testing.T) {
	for _, expr := range []string{
		`^ID-[0-9]{2,4}$`, `^(alpha|beta)(?:-[[:upper:]]+)?$`, `(?i)^(key)\s*:\s*\w+$`,
		`^([α-ω]+)(?:元)?$`, `^(?:.)(?:a.*z)$`, `\b(a|Z)\b`,
	} {
		got := goPatternSubjects([]string{expr, expr})
		re := regexp.MustCompile(expr)
		if len(got) < 1 || len(got) > 2 {
			t.Errorf("unexpected examples %q: %q", expr, got)
		}
		for _, s := range got {
			if !re.MatchString(s) || len(s) > 64 {
				t.Errorf("unexpected %q for %q", s, expr)
			}
		}
	}
	if got := goPatternSubjects([]string{"[", "plain", `^(?:ab){500}$`, `^(?:){999}$`, strings.Repeat("?", 1000)}); len(got) != 0 {
		t.Fatal(got)
	}
}

func TestGoTextSeedBudget(t *testing.T) {
	tree, err := parser.ParseFile(token.NewFileSet(), "", `package example
func Convert(a string, b []byte) {}
func Inspect(x string) {}
`, 0)
	if err != nil {
		t.Fatal(err)
	}
	heavy := tree.Decls[0].(*ast.FuncDecl)
	simple := tree.Decls[1].(*ast.FuncDecl)
	tests := []Input{{Source: "test", Args: []any{"kept"}}}
	for _, fn := range []*ast.FuncDecl{simple, heavy} {
		old := goInputs(goSeeds{}, fn, tests)
		var extra []Input
		plain := goInputs(goSeeds{lexical: true, patterns: []string{"custom"}, textExtra: &extra}, fn, tests)
		if encode(plain) != encode(old) {
			t.Fatal("changed constructor input pool")
		}
		next := append(plain, extra...)
		if len(next) > 96 || len(old) > len(next) || encode(next[:len(old)]) != encode(old) {
			t.Fatal("existing inputs displaced")
		}
		if fn == simple && len(next) == len(old) {
			t.Fatal("no extra probes")
		}
	}
}

func TestGoTextInputsAcrossCallers(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go unavailable")
	}
	const source = `package sample
import "regexp"
var matcher=regexp.MustCompile("^sku-[A-Z][0-9]{3}$")
func Accept(b []byte)bool{return matcher.Match(b)}
func classify(x string) bool{
  for i,r:=range x {
    switch {
    case i>0 && x[i-1]>='0' && x[i-1]<='9' && r=='-':return true
    }
  }
  return false
}
func Public(x string)bool{return classify(x)}
`
	roots := [2]string{t.TempDir(), t.TempDir()}
	edited := strings.NewReplacer("sku-", "ref-", "return true", "return false").Replace(source)
	for i, text := range []string{source, edited} {
		if err := os.WriteFile(filepath.Join(roots[i], "probe.go"), []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cleanup := withGoCache(context.Background())
	defer cleanup()
	ts, err := goTargets(ctx, roots[0], "probe.go", []int{3, 8})
	if err != nil {
		t.Fatal(err)
	}
	tested := 0
	for _, target := range ts {
		if target.Name != "Public" && target.Name != "Accept" {
			continue
		}
		tested++
		report := Report{Sources: map[string]int{}}
		cmp := comparison{Report: &report, ctx: ctx, roots: roots}
		cmp.batch(target, &Coverage{Path: target.Path, Function: target.Name})
		if len(report.Changes) == 0 {
			t.Fatalf("missed %s: %s", target.Name, encode(report))
		}
		ch := report.Changes[0]
		if ch.Before.Value != true || ch.After.Value != false || ch.Input.Source != "generated" {
			t.Fatal(encode(ch))
		}
		_, key, _ := strings.Cut(ch.Replay, "--replay ")
		cases, err := loadCases(Options{Replay: key})
		if err != nil || len(cases) != 1 {
			t.Fatal(err, encode(cases))
		}
		out, reason := pair(ctx, roots, target, []Input{cases[0].Input})
		if reason != "" || encode(out[0][0]) != encode(ch.Before) || encode(out[1][0]) != encode(ch.After) {
			t.Fatal(reason, encode(out))
		}
	}
	if tested != 2 {
		t.Fatalf("tests ran for %d targets", tested)
	}
}
