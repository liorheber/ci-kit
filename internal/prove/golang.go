package prove

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"go/ast"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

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
type goProbeKey struct {
	root, path string
	trace      *goReachPlan
}
type goCache struct {
	mu       sync.Mutex
	binaries map[goProbeKey]string
	failures map[goProbeKey]error
	packages map[string]*goPackage
}

func withGoCache(ctx context.Context) (context.Context, func()) {
	c := &goCache{
		binaries: make(map[goProbeKey]string),
		failures: make(map[goProbeKey]error),
		packages: make(map[string]*goPackage),
	}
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
	if !filepath.IsLocal(t.Path) || !strings.HasSuffix(t.Path, ".go") || strings.HasSuffix(t.Path, "_test.go") {
		return nil, fmt.Errorf("go: expected a local Go source file")
	}
	dir := filepath.Dir(filepath.Join(root, t.Path))
	pkg, err := readGoPackage(ctx, dir)
	if err != nil {
		return nil, err
	}
	if d := pkg.funcs[t.Name]; d == nil || d.path != filepath.Base(t.Path) {
		return nil, fmt.Errorf("go: declaration not found")
	}
	plan, _ := ctx.Value(goReachKey{}).(*goReachPlan)
	key := goProbeKey{root, dir, plan}
	c.mu.Lock()
	binary, err := c.binaries[key], c.failures[key]
	c.mu.Unlock()
	if binary == "" && err == nil {
		binary, err = buildGoProbe(ctx, root, dir, pkg)
		c.mu.Lock()
		if err != nil {
			// Missing offline dependencies affect every caller. Avoid paying
			// for the same unsuccessful build once per target.
			c.failures[key] = err
		} else {
			c.binaries[key] = binary
		}
		c.mu.Unlock()
	}
	if err != nil {
		return nil, err
	}
	// Preserve setup and prior calls in the same process as their target.
	// Only independent calls may be separated across probe boundaries.
	for _, in := range inputs {
		if in.Step != "" || in.Source == "setup" {
			return goProbeBatch(ctx, dir, binary, t.Name, inputs)
		}
	}
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	// A partial drain may leave a live producer behind. Give each such
	// invocation a fresh process and batch all adjacent ordinary calls.
	var outcomes []Outcome
	for len(inputs) > 0 {
		n := 0
		for _, in := range inputs {
			if _, drain := in.Kwargs["$drain"]; drain {
				break
			}
			n++
		}
		n = max(n, 1)
		batch, err := goProbeBatch(ctx, dir, binary, t.Name, inputs[:n])
		if err != nil {
			return nil, err
		}
		outcomes = append(outcomes, batch...)
		inputs = inputs[n:]
	}
	return outcomes, nil
}

func goProbeBatch(ctx context.Context, dir, binary, name string, inputs []Input) ([]Outcome, error) {
	request, err := json.Marshal(map[string]any{"name": name, "inputs": inputs})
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
	if ctx.Value(goReachKey{}) != nil && len(outcomes) == 1 {
		var hits []int
		if decoder.Decode(&hits) == nil && len(hits) <= 128 {
			outcomes[0].entered = hits
		}
	}
	return outcomes, nil
}

func buildGoProbe(ctx context.Context, root, dir string, pkg *goPackage) (string, error) {
	// Compile all package declarations once. Never interpolate a replay name.
	var functions strings.Builder
	for _, d := range pkg.decls {
		fn := d.fn
		if fn == nil || goName(fn) == "" {
			continue
		}
		key := goName(fn)
		expr := key
		if fn.Recv != nil {
			if ptr, ok := fn.Recv.List[0].Type.(*ast.StarExpr); ok {
				expr = "(*" + ptr.X.(*ast.Ident).Name + ")." + fn.Name.Name
			}
		}
		fmt.Fprintf(&functions, "%q: %s,\n", key, expr)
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
	var webImports, webProbe string
	if len(pkg.httpNames) > 0 {
		webImports, webProbe = goProbeHTTPImports, goProbeHTTP
	}
	var entries, begin string
	plan, _ := ctx.Value(goReachKey{}).(*goReachPlan)
	if plan != nil {
		entries, begin = goEntryProbe, "defer ciKitStartEntries()()"
	}
	_, err = fmt.Fprintf(probe, goProbeSource, pkg.name, webImports, functions.String(), webProbe+pkg.streamProbe()+pkg.recorders.probe()+entries, begin)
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
	module := goWorkspace(ctx, dir) != "" || hasGoModule(root, dir)
	if module || plan != nil {
		var replacements map[string]string
		if plan != nil {
			files, cleanup, err := goEntryOverlay(dir, pkg, plan)
			defer cleanup()
			if err != nil {
				os.RemoveAll(out)
				return "", err
			}
			replacements = maps.Clone(files)
		}
		// Compile the actual package (including assembly and embedded files)
		// while excluding existing tests, test-only imports and TestMain.
		overlay, err := goTestOverlay(ctx, dir, pkg.testFiles, replacements)
		if err != nil {
			os.RemoveAll(out)
			return "", err
		}
		defer os.Remove(overlay)
		args = append(args, "-overlay="+filepath.Base(overlay))
	}
	if module {
		args = append(args, ".")
	} else {
		// Standalone Go sources need no go.mod.
		args = append(args, pkg.files...)
		args = append(args, "./"+filepath.Base(probe.Name()))
	}
	if _, err := runProcess(ctx, dir, nil, "go", args...); err != nil {
		os.RemoveAll(out)
		return "", fmt.Errorf("go: compile probe: %w", err)
	}
	return binary, nil
}

func hasGoModule(root, dir string) bool {
	for {
		if info, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil && info.Mode().IsRegular() {
			return true
		}
		if dir == root || filepath.Dir(dir) == dir {
			return false
		}
		dir = filepath.Dir(dir)
	}
}

func goTestOverlay(ctx context.Context, dir string, tests []string, replace map[string]string) (string, error) {
	f, err := os.CreateTemp(dir, ".ci-kit-overlay-*.json")
	if err != nil {
		return "", err
	}
	if _, ok := ctx.Value(sandboxKey{}).(containers); ok {
		err = f.Chmod(0644)
	}
	if err == nil {
		if replace == nil {
			replace = map[string]string{}
		}
		for _, name := range tests {
			replace[name] = ""
		}
		err = json.NewEncoder(f).Encode(map[string]any{"Replace": replace})
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		os.Remove(f.Name())
		return "", err
	}
	return f.Name(), nil
}
