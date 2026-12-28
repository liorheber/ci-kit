package prove

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGoImmediateConstructorExamples(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "sub", "impl")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	for file, src := range map[string]string{
		"go.mod":     "module example.net/outer\n",
		"sub/go.mod": "module \"example.net/tool/v2\" // nested module\n",
		"sub/impl/reader.go": `package stream
type Reader struct { prefix string }
func (r *Reader) Read(key string) string { return r.prefix + key }
type Other struct{}
func (Other) Read(key string) string { return key }
func NewReader(prefix string) *Reader { return &Reader{prefix} }
func New(prefix string) *Reader { return &Reader{prefix+"!"} }
func newEmpty() *Reader { return &Reader{} }
func NewOther(prefix string) Other { return Other{} }
func NewValue() Reader { return Reader{} }
func NewPair() (*Reader, error) { return &Reader{}, nil }
func Parse(prefix string) *Reader { return &Reader{prefix} }
type Source interface { Read(string) string }
func NewSource() Source { return &Reader{} }
func NewUnknown(flag bool) Source { if flag { return &Reader{} }; return Other{} }
`,
		"sub/impl/reader_test.go": `package stream
func example() {
	NewReader("one").Read("key")
	New("one").Read("key")
	NewReader("one").Read("key")
	newEmpty().Read("local")
	NewOther("unknown").Read("other")
	NewSource().Read("from-interface")
	cases := []struct{ prefix, key, want string }{
		{"two","first","hidden"}, {"three","second","hidden"},
	}
	for _, tc := range cases { NewReader(tc.prefix).Read(tc.key) }
}
func unsupported() {
	NewReader("prior").Reset().Read("ignored")
	r:=NewReader("saved")
	r.Read("after-mutation")
	NewValue().Read("pointer-method-on-value")
	NewPair().Read("multiple-results")
	NewUnknown(true).Read("ambiguous")
	NewReader().Read("bad-arity")
	NewReader("bad-method-arity").Read()
	NewReader(compute()).Read("dynamic")
	NewReader("dynamic").Read(compute())
	Parse("not-an-allowed-constructor").Read("other")
	NewReader := func(string) *Reader { return &Reader{} }
	NewReader("shadowed").Read("local")
}
`,
		"sub/impl/stream_test.go": `package stream_test
import (
	source "example.net/tool/v2/impl"
	stream "example.net/unrelated/impl"
)
func example() {
	stream.NewReader("wrong").Read("package")
	source.NewReader("alias").Read("here")
	source.newEmpty().Read("not-exported")
	source := fake{}
	source.NewReader("shadowed").Read("alias")
}
`,
		"sub/impl/unnamed_test.go": `package stream_test
import "example.net/tool/v2/impl"
func example() { stream.NewReader("implicit").Read("import") }
`,
		"sub/impl/wrong_test.go": `package stream_test
import stream "example.net/outer/sub/impl"
func example() { stream.NewReader("wrong").Read("module") }
`,
	} {
		if err := os.WriteFile(filepath.Join(root, file), []byte(src), 0600); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cleanup := withGoCache(context.Background())
	defer cleanup()
	targets, err := goTargets(ctx, root, "sub/impl/reader.go", []int{3})
	if err != nil || len(targets) != 1 || targets[0].Name != "Reader.Read" {
		t.Fatalf("targets: %+v %v", targets, err)
	}
	var got []string
	for _, in := range targets[0].Inputs {
		if in.Source == "test" {
			got = append(got, encode(in.Kwargs["$new"])+encode(in.Args))
		}
	}
	want := `"NewReader"[["one"],"key"]
"New"[["one"],"key"]
"newEmpty"[[],"local"]
"NewSource"[[],"from-interface"]
"NewReader"[["two"],"first"]
"NewReader"[["three"],"second"]
"NewReader"[["alias"],"here"]
"NewReader"[["implicit"],"import"]`
	if strings.Join(got, "\n") != want {
		t.Fatalf("unexpected constructor examples: %s", strings.Join(got, "\n"))
	}
}

func TestGoExampleImportBoundaries(t *testing.T) {
	parent := t.TempDir()
	if err := os.WriteFile(filepath.Join(parent, "go.mod"), []byte("module example.org/outer\n"), 0600); err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(parent, "src")
	dir := filepath.Join(root, "nested")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if path := goExampleImport(ctx, root, dir); path != "" {
		t.Fatalf("accepted a module outside the snapshot: %s", path)
	}
	ctx = context.WithValue(ctx, goLayoutKey{}, goLayout{prefix: "example.org/legacy"})
	if path := goExampleImport(ctx, root, dir); path != "example.org/legacy/nested" {
		t.Fatalf("unexpected legacy path: %q", path)
	}
}
