package prove

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
)

//go:embed java_probe.java
var javaSource string

type javaMethod struct {
	Name       string
	Start, End int
	Params     []string
	Literals   []any
}

type javaProbe struct {
	Class   string
	Methods []javaMethod
	dir     string
	once    sync.Once
	err     error
}

type javaCacheKey struct{}
type javaCache struct {
	baseRoot string
	mu       sync.Mutex
	probes   map[string]*javaProbe
}

// One compilation per file and revision. Confirmations still run in fresh JVMs.
func withJavaCache(ctx context.Context, baseRoot string) (context.Context, func()) {
	c := &javaCache{baseRoot: baseRoot, probes: make(map[string]*javaProbe)}
	return context.WithValue(ctx, javaCacheKey{}, c), func() {
		for _, probe := range c.probes {
			if probe.dir != "" {
				os.RemoveAll(probe.dir)
			}
		}
	}
}

func loadJavaProbe(ctx context.Context, root, path string) (*javaProbe, func(), error) {
	cleanup := func() {}
	c, _ := ctx.Value(javaCacheKey{}).(*javaCache)
	if c == nil {
		ctx, cleanup = withJavaCache(ctx, "")
		c = ctx.Value(javaCacheKey{}).(*javaCache)
	}
	key := filepath.Join(root, path)
	c.mu.Lock()
	p := c.probes[key]
	if p == nil {
		p = &javaProbe{}
		c.probes[key] = p
	}
	c.mu.Unlock()
	p.once.Do(func() {
		p.err = p.compile(ctx, root, path)
		compiledIn(ctx, root, root)
	})
	return p, cleanup, p.err
}

func (p *javaProbe) classPath(ctx context.Context) string {
	if _, sandboxed := ctx.Value(sandboxKey{}).(containers); sandboxed {
		return "/tmp/" + filepath.Base(p.dir)
	}
	return p.dir
}

func (p *javaProbe) compile(ctx context.Context, root, path string) error {
	if !filepath.IsLocal(path) || filepath.Ext(path) != ".java" {
		return errors.New("java: expected a local Java file")
	}
	dir, err := os.MkdirTemp("", "ci-kit-java-probe-")
	if err != nil {
		return err
	}
	p.dir = dir
	// Only the embedded program goes in the read-only guest mount. javac
	// writes class files under the guest's private /tmp, or our private dir.
	f, err := os.CreateTemp(root, "CIKitProbe*.java")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, sandboxed := ctx.Value(sandboxKey{}).(containers); sandboxed {
		err = f.Chmod(0644)
	}
	if err == nil {
		_, err = f.WriteString(javaSource)
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	cp := p.classPath(ctx)
	if _, err = runProcess(ctx, root, nil, "javac", "-proc:none", "-encoding", "UTF-8", "-classpath", cp, "-d", cp, "./"+filepath.Base(f.Name())); err != nil {
		return err
	}
	// The filename is data, never a compiler option or an @argument file.
	data, err := runProcess(ctx, root, nil, "java", "-cp", cp, "CIKitProbe", "scan", "./"+path, cp)
	if err != nil {
		return err
	}
	switch string(bytes.TrimSpace(data)) {
	case "missing_dependency":
		return errModuleMissing
	case "compile_error":
		return errSourceSyntax
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	if err = dec.Decode(p); err != nil {
		return errors.New("java: invalid discovery response")
	}
	return nil
}

func javaTargets(ctx context.Context, root, path string, lines []int) ([]Target, error) {
	p, cleanup, err := loadJavaProbe(ctx, root, path)
	defer cleanup()
	if err != nil {
		return nil, err
	}
	var examples map[string][]Input
	if c, _ := ctx.Value(javaCacheKey{}).(*javaCache); c != nil && root == c.baseRoot {
		examples = p.examples(ctx, root, path)
	}
	var targets []Target
	for _, m := range p.Methods {
		for _, line := range lines {
			if line >= m.Start && line <= m.End {
				targets = append(targets, Target{Path: path, Name: m.Name, Inputs: append(examples[m.Name], javaInputs(m)...)})
				break
			}
		}
	}
	return targets, nil
}

// Only look for the named class's visible tests beside the base source or
// under the corresponding Maven/Gradle test tree. Parse, never execute.
func (p *javaProbe) examples(ctx context.Context, root, path string) map[string][]Input {
	stem := strings.TrimSuffix(path, ".java")
	stems := []string{stem}
	if other := strings.Replace("/"+stem, "/src/main/java/", "/src/test/java/", 1)[1:]; other != stem {
		stems = append(stems, other)
	}
	var files []string
	for _, name := range stems {
		for _, suffix := range []string{"Test.java", "Tests.java"} {
			file := name + suffix
			info, err := os.Lstat(filepath.Join(root, file))
			if err == nil && info.Mode().IsRegular() && info.Size() <= 256<<10 {
				files = append(files, "./"+file)
			}
		}
	}
	if len(files) == 0 {
		return nil
	}
	args := []string{"-cp", p.classPath(ctx), "CIKitProbe", "examples", p.Class[strings.LastIndex(p.Class, ".")+1:]}
	data, err := runProcess(ctx, root, nil, "java", append(args, files...)...)
	if err != nil {
		return nil
	}
	var calls []struct {
		Name string
		Args []any
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	if dec.Decode(&calls) != nil {
		return nil
	}
	examples := map[string][]Input{}
	for _, c := range calls {
		if len(examples[c.Name]) < 24 && len(encode(c.Args)) <= 8192 {
			examples[c.Name] = append(examples[c.Name], Input{Args: c.Args, Source: "test"})
		}
	}
	return examples
}

// A narrow data protocol avoids a JSON dependency in the isolated JDK.
// Delimiters cannot occur in base64 text or JSON numbers.
func javaArg(v any) string {
	switch x := v.(type) {
	case string:
		return "s" + base64.StdEncoding.EncodeToString([]byte(x))
	case []any:
		var items []string
		for _, elem := range x {
			if _, nested := elem.([]any); nested {
				return "?"
			}
			items = append(items, javaArg(elem))
		}
		return "a" + strings.Join(items, ",")
	case nil, bool, json.Number, int, int64, float64:
		return encode(x)
	}
	return "?"
}

func javaRun(ctx context.Context, root string, t Target, inputs []Input) ([]Outcome, error) {
	p, cleanup, err := loadJavaProbe(ctx, root, t.Path)
	defer cleanup()
	if err != nil {
		return nil, err
	}
	var request bytes.Buffer
	for _, in := range inputs {
		name := t.Name
		if in.Step != "" {
			name = in.Step
		}
		if len(in.Kwargs) != 0 || in.Typed || len(in.Then)+len(in.Prepare)+len(in.Receiver) > 0 {
			name = ""
		}
		request.WriteString(javaArg(name))
		for _, arg := range in.Args {
			request.WriteByte('\t')
			request.WriteString(javaArg(arg))
		}
		request.WriteByte('\n')
	}
	sequence := len(inputs) > 0 && inputs[0].Source == "setup"
	data, err := runProcess(ctx, root, request.Bytes(), "java", "-cp", p.classPath(ctx), "CIKitProbe", "run", p.Class, strconv.FormatBool(sequence))
	if err != nil {
		return nil, err
	}
	var results []Outcome
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	if dec.Decode(&results) != nil || len(results) != len(inputs) {
		return nil, errors.New("java: invalid probe results")
	}
	return results, nil
}
