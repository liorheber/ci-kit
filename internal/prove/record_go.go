package prove

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"go/ast"
	"os"
	"path/filepath"
	"strings"
)

// recordGo instruments a separate disposable base snapshot. Neither comparison
// checkout ever contains the probes or any writes made by the base tests.
func recordGo(ctx context.Context, o Options, root, path string, files []string) ([]Case, int, bool, error) {
	if !filepath.IsLocal(path) || filepath.ToSlash(filepath.Clean(path)) != path ||
		strings.HasPrefix(path, "-") || strings.ContainsAny(path, "\\:\r\n\x00") {
		return nil, 0, false, errors.New("expected a repository-relative Go package directory")
	}
	dir := filepath.Join(root, path)
	// Choose build constraints before mounting the instrumented snapshot.
	indexCtx := ctx
	if o.Sandbox != "" {
		indexCtx = context.WithValue(ctx, sandboxKey{}, containers{})
	}
	pkg, err := readGoPackage(indexCtx, dir)
	if err != nil {
		return nil, 0, false, err
	}
	wanted := map[string]bool{}
	for _, p := range files {
		if filepath.ToSlash(filepath.Dir(p)) == path && strings.HasSuffix(p, ".go") {
			wanted[filepath.Base(p)] = true
		}
	}
	if len(wanted) == 0 || pkg.name == "" {
		return nil, 0, false, errors.New("no changed Go sources in recording package")
	}
	helper, err := os.CreateTemp(dir, "zz_cikit_record_*.go")
	if err != nil {
		return nil, 0, false, err
	}
	filename := filepath.Base(helper.Name())
	marker := strings.TrimSuffix(filename, ".go")
	_, err = fmt.Fprintf(helper, goRecorderSource, pkg.name, marker)
	if closeErr := helper.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return nil, 0, false, err
	}

	allowed, err := instrumentGo(pkg, dir, path, marker, wanted)
	if err != nil || len(allowed) == 0 {
		return nil, 0, false, err
	}
	args := []string{"test", "-v", "-vet=off", "-count=1"}
	if goWorkspace(ctx, dir) != "" || hasGoModule(root, dir) {
		args = append(args, ".")
	} else {
		args = append(args, pkg.files...)
		args = append(args, "./"+filename)
		for _, test := range pkg.testFiles {
			args = append(args, "./"+test)
		}
	}
	if o.Sandbox != "" {
		var dispose func()
		ctx, dispose, err = startSandboxes(ctx, []string{root}, []string{o.Sandbox}, o.Timeout)
		if err != nil {
			return nil, 0, false, err
		}
		defer dispose()
	}
	output, err := runProcess(ctx, dir, nil, "go", args...)
	if err != nil {
		return nil, 0, false, fmt.Errorf("base Go tests failed (check package, dependencies and timeout): %w", err)
	}
	var calls []Case
	skipped := 0
	limited := false
	counts := map[string]int{}
	for _, line := range bytes.Split(output, []byte("\n")) {
		data, ok := bytes.CutPrefix(line, []byte(marker+":"))
		if !ok {
			continue
		}
		if string(data) == "limit" || len(calls) >= 1024 {
			limited = true
			continue
		}
		if len(data) == 0 || len(data) > 4096 {
			skipped++
			continue
		}
		var c Case
		decoder := json.NewDecoder(bytes.NewReader(data))
		decoder.UseNumber()
		decoder.DisallowUnknownFields()
		if decoder.Decode(&c) != nil || c.validate() != nil || allowed[c.Function] != c.Path ||
			len(c.Setup)+len(c.PriorArgs)+len(c.Kwargs) > 0 || counts[c.Function] >= o.MaxInputs {
			skipped++
			continue
		}
		c.Source = "recorded"
		calls = append(calls, c)
		counts[c.Function]++
	}
	return calls, skipped, limited, nil
}

func instrumentGo(pkg *goPackage, dir, path, marker string, wanted map[string]bool) (map[string]string, error) {
	allowed := map[string]string{}

	type edit struct {
		pos  int
		text string
	}
	edits := map[string][]edit{}
	for _, d := range pkg.decls {
		if d.fn == nil || !wanted[d.path] || goName(d.fn) == "" {
			continue
		}
		name := goName(d.fn)
		args := captureArguments(d.fn)
		file := filepath.ToSlash(filepath.Join(path, d.path))
		allowed[name] = file
		// Use the physical brace position, ignoring //line directives. Insert
		// one statement with no line breaks so stack trace line numbers stay put.
		pos := pkg.fs.PositionFor(d.fn.Body.Lbrace, false).Offset + 1
		statement := fmt.Sprintf("%s(%q,%q%s);", marker, file, name, args)
		edits[d.path] = append(edits[d.path], edit{pos, statement})
	}
	for file, list := range edits {
		filename := filepath.Join(dir, file)
		src, err := os.ReadFile(filename)
		if err != nil {
			return nil, err
		}
		var out bytes.Buffer
		start := 0
		for _, e := range list {
			out.Write(src[start:e.pos])
			out.WriteString(e.text)
			start = e.pos
		}
		out.Write(src[start:])
		if err := os.WriteFile(filename, out.Bytes(), 0600); err != nil {
			return nil, err
		}
	}
	return allowed, nil
}

// Pass addresses so the recorder can reject interface arguments whose
// dynamic types would be lost on JSON replay. Report unnamed parameters
// only when their function actually runs. A final variadic slice is flattened.
func captureArguments(fn *ast.FuncDecl) string {
	var args strings.Builder
	mode := ",0"
	for _, group := range []*ast.FieldList{fn.Recv, fn.Type.Params} {
		if group == nil {
			continue
		}
		for _, field := range group.List {
			if len(field.Names) == 0 {
				return ",-1"
			}
			if _, variadic := field.Type.(*ast.Ellipsis); variadic {
				mode = ",1"
			}
			for _, arg := range field.Names {
				if arg.Name == "_" {
					return ",-1"
				}
				args.WriteString(",&" + arg.Name)
			}
		}
	}
	return mode + args.String()
}

// Restrict dynamic capture to plain JSON-compatible values. Skip shared
// storage, custom codecs, unexported state and unusually large arguments.
// A per-process cap bounds the protocol even if tests call a hot function.
const goRecorderSource = `package %[1]s

import (
	ciJSON "encoding/json"
	ciFmt "fmt"
	ciOS "os"
	ciReflect "reflect"
	ciSync "sync"
	ciUTF8 "unicode/utf8"
)

var %[2]sMu ciSync.Mutex
var %[2]sSeen = make(map[string]bool)
var %[2]sCount, %[2]sSkipped int
var %[2]sLimited bool

func %[2]s(file, name string, mode int, refs ...interface{}) {
	%[2]sMu.Lock()
	defer %[2]sMu.Unlock()
	// Unrepresentable arguments must not spend a slot reserved for
	// a valid call. Bound failed encodings and diagnostic traffic too.
	if %[2]sLimited { return }
	if %[2]sCount >= 1024 || %[2]sSkipped >= 8192 {
		ciFmt.Fprintln(ciOS.Stderr, "\n%[2]s:limit")
		%[2]sLimited=true
		return
	}
	skip := func() {
		ciFmt.Fprintln(ciOS.Stderr, "\n%[2]s:")
		%[2]sSkipped++
	}
	if mode < 0 {
		skip()
		return
	}
	args := make([]interface{}, 0, len(refs))
	seen := make(map[uintptr]bool)
	budget := 4096
	var check func(ciReflect.Value, int) bool
	check = func(v ciReflect.Value, depth int) bool {
		budget--
		if budget < 0 || depth > 16 || !v.CanInterface() {
			return false
		}
		for _, method := range []string{"MarshalJSON", "UnmarshalJSON", "MarshalText", "UnmarshalText"} {
			if _, ok := ciReflect.PtrTo(v.Type()).MethodByName(method); ok {
				return false
			}
		}
		switch v.Kind() {
		case ciReflect.Bool, ciReflect.Int, ciReflect.Int8, ciReflect.Int16, ciReflect.Int32, ciReflect.Int64,
			ciReflect.Uint, ciReflect.Uint8, ciReflect.Uint16, ciReflect.Uint32, ciReflect.Uint64, ciReflect.Float32, ciReflect.Float64:
			return true
		case ciReflect.String:
			budget -= v.Len()
			return budget >= 0 && ciUTF8.ValidString(v.String())
		case ciReflect.Slice, ciReflect.Ptr, ciReflect.Map:
			if v.IsNil() {
				return true
			}
			if seen[v.Pointer()] {
				return false
			}
			seen[v.Pointer()] = true
			if v.Kind() == ciReflect.Ptr {
				return check(v.Elem(), depth+1)
			}
			if v.Kind() == ciReflect.Map {
				if v.Type().Key().Kind() != ciReflect.String {
					return false
				}
				it := v.MapRange()
				for it.Next() {
					if !check(it.Key(), depth+1) || !check(it.Value(), depth+1) {
						return false
					}
				}
				return true
			}
			fallthrough
		case ciReflect.Array:
			for i := 0; i < v.Len(); i++ {
				if !check(v.Index(i), depth+1) {
					return false
				}
			}
			return true
		case ciReflect.Struct:
			for i := 0; i < v.NumField(); i++ {
				if v.Type().Field(i).Anonymous || v.Type().Field(i).Tag.Get("json") != "" || !check(v.Field(i), depth+1) {
					return false
				}
			}
			return true
		}
		return false
	}
	for i, ref := range refs {
		v := ciReflect.ValueOf(ref).Elem()
		if !check(v, 0) {
			skip()
			return
		}
		if mode == 1 && i == len(refs)-1 {
			// An explicitly supplied empty slice differs from nil, but
			// cannot be represented by a flat list of variadic arguments.
			if !v.IsNil() && v.Len() == 0 {
				skip()
				return
			}
			for j := 0; j < v.Len(); j++ {
				args = append(args, v.Index(j).Interface())
			}
		} else {
			args = append(args, v.Interface())
		}
	}
	data, err := ciJSON.Marshal(map[string]interface{}{"path": file, "function": name, "args": args})
	if err != nil || len(data) > 4096 {
		skip()
		return
	}
	if %[2]sSeen[string(data)] {
		return
	}
	%[2]sSeen[string(data)] = true
	%[2]sCount++
	ciFmt.Fprintln(ciOS.Stderr, "\n%[2]s:"+string(data))
}
`
