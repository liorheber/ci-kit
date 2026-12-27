package prove

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"go/ast"
	"go/build"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

func goTargets(ctx context.Context, root, path string, lines []int) ([]Target, error) {
	if strings.HasSuffix(path, "_test.go") {
		return nil, nil
	}
	fs := token.NewFileSet()
	file, err := parser.ParseFile(fs, filepath.Join(root, path), nil, parser.SkipObjectResolution)
	if err != nil {
		return nil, err
	}
	var targets []Target
	var tests map[string][]Input
	for _, decl := range file.Decls {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || goName(fn) == "" {
			continue
		}
		// Ignore //line directives, since git reports physical line numbers.
		start, end := fs.PositionFor(fn.Pos(), false).Line, fs.PositionFor(fn.End(), false).Line
		for _, line := range lines {
			if line >= start && line <= end {
				if tests == nil {
					tests = goTestInputs(filepath.Dir(filepath.Join(root, path)), file.Name.Name)
				}
				name := goName(fn)
				targets = append(targets, Target{Path: path, Name: name, Inputs: goInputs(file, fn, tests[name])})
				break
			}
		}
	}
	return targets, nil
}

func goName(fn *ast.FuncDecl) string {
	if fn.Type.TypeParams != nil || fn.Body == nil || fn.Name.Name == "_" {
		return ""
	}
	if fn.Recv == nil {
		if fn.Name.Name == "init" || fn.Name.Name == "main" {
			return ""
		}
		return fn.Name.Name
	}
	recv := fn.Recv.List[0].Type
	if ptr, ok := recv.(*ast.StarExpr); ok {
		recv = ptr.X
	}
	if id, ok := recv.(*ast.Ident); ok {
		return id.Name + "." + fn.Name.Name
	}
	return ""
}

// Each revision lives in its own immutable snapshot for one comparison. Reuse
// the compiled probe, but start a fresh process for each confirmation.
type goCacheKey struct{}
type goProbeKey struct{ root, path string }
type goCache struct {
	mu       sync.Mutex
	binaries map[goProbeKey]string
}

func withGoCache(ctx context.Context) (context.Context, func()) {
	c := &goCache{binaries: make(map[goProbeKey]string)}
	return context.WithValue(ctx, goCacheKey{}, c), func() {
		for _, binary := range c.binaries {
			os.RemoveAll(filepath.Dir(binary))
		}
	}
}

func goRun(ctx context.Context, root string, t Target, inputs []Input) ([]Outcome, error) {
	c, _ := ctx.Value(goCacheKey{}).(*goCache)
	if c == nil {
		var cleanup func()
		ctx, cleanup = withGoCache(ctx)
		defer cleanup()
		c = ctx.Value(goCacheKey{}).(*goCache)
	}
	key := goProbeKey{root, t.Path}
	c.mu.Lock()
	binary := c.binaries[key]
	c.mu.Unlock()
	dir := filepath.Dir(filepath.Join(root, t.Path))
	if binary == "" {
		var err error
		binary, err = buildGoProbe(ctx, dir, t)
		if err != nil {
			return nil, err
		}
		c.mu.Lock()
		c.binaries[key] = binary
		c.mu.Unlock()
	}
	request, err := json.Marshal(map[string]any{"name": t.Name, "inputs": inputs})
	if err != nil {
		return nil, err
	}
	data, err := runProcess(ctx, dir, request, binary, "-test.run=^TestCIKitProbe$")
	if err != nil {
		return nil, err
	}
	// Ignore incidental output from package initialization and the test driver.
	_, response, ok := bytes.Cut(data, []byte("\nCIKIT-RESULT:"))
	if !ok {
		return nil, fmt.Errorf("go: missing probe results")
	}
	var outcomes []Outcome
	decoder := json.NewDecoder(bytes.NewReader(response))
	decoder.UseNumber()
	if err := decoder.Decode(&outcomes); err != nil || len(outcomes) != len(inputs) {
		return nil, fmt.Errorf("go: invalid probe results")
	}
	return outcomes, nil
}

func buildGoProbe(ctx context.Context, dir string, t Target) (string, error) {
	if !filepath.IsLocal(t.Path) || !strings.HasSuffix(t.Path, ".go") || strings.HasSuffix(t.Path, "_test.go") {
		return "", fmt.Errorf("go: expected a local Go source file")
	}
	name := filepath.Base(t.Path)
	file, err := parser.ParseFile(token.NewFileSet(), filepath.Join(dir, name), nil, parser.SkipObjectResolution)
	if err != nil {
		return "", err
	}
	// Compile all callable declarations in this file once. Never interpolate
	// an untrusted replay name directly into generated Go.
	var functions strings.Builder
	foundTarget := false
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || goName(fn) == "" {
			continue
		}
		key := goName(fn)
		foundTarget = foundTarget || key == t.Name
		expr := key
		if fn.Recv != nil {
			if ptr, ok := fn.Recv.List[0].Type.(*ast.StarExpr); ok {
				expr = "(*" + ptr.X.(*ast.Ident).Name + ")." + fn.Name.Name
			}
		}
		fmt.Fprintf(&functions, "%q: %s,\n", key, expr)
	}
	if !foundTarget {
		return "", fmt.Errorf("go: declaration not found")
	}
	// Named files exclude repository tests (including TestMain). Preserve
	// build constraints when selecting source files for this platform.
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", err
	}
	var files []string
	found := false
	for _, entry := range entries {
		n := entry.Name()
		if !entry.Type().IsRegular() || !strings.HasSuffix(n, ".go") || strings.HasSuffix(n, "_test.go") {
			continue
		}
		match, err := build.Default.MatchFile(dir, n)
		if err != nil {
			return "", err
		}
		if match {
			files = append(files, "./"+n)
			found = found || n == name
		}
	}
	if !found {
		return "", fmt.Errorf("go: excluded by build constraints")
	}
	probe, err := os.CreateTemp(dir, "zz_cikit_*_test.go")
	if err != nil {
		return "", err
	}
	defer os.Remove(probe.Name())
	if _, ok := ctx.Value(sandboxKey{}).(containers); ok {
		if err = probe.Chmod(0644); err != nil {
			probe.Close()
			return "", err
		}
	}
	_, err = fmt.Fprintf(probe, goProbeSource, file.Name.Name, functions.String())
	closeErr := probe.Close()
	if err != nil {
		return "", err
	}
	if closeErr != nil {
		return "", closeErr
	}
	out, err := os.MkdirTemp("", "ci-kit-go-probe-")
	if err != nil {
		return "", err
	}
	binary := filepath.Join(out, "probe.test")
	args := []string{"test", "-c", "-vet=off", "-o", binary}
	args = append(args, files...)
	args = append(args, "./"+filepath.Base(probe.Name()))
	if _, err := runProcess(ctx, dir, nil, "go", args...); err != nil {
		os.RemoveAll(out)
		return "", fmt.Errorf("go: compile probe: %w", err)
	}
	return binary, nil
}
