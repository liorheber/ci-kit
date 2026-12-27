package prove

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestJavaGeneration(t *testing.T) {
	m := javaMethod{Params: []string{"long", "java.lang.String"}, Literals: []any{json.Number("9007199254740993"), "ship"}}
	want := map[string]bool{`[9007199254740992,"a"]`: true, `[9007199254740993,"a"]`: true, `[9007199254740994,"a"]`: true, `[0,"ship"]`: true}
	for _, in := range javaInputs(m) {
		delete(want, encode(in.Args))
	}
	if len(want) > 0 {
		t.Fatalf("missing probes: %v", want)
	}
	if len(javaInputs(javaMethod{Params: []string{"Object"}})) > 0 {
		t.Fatal("unknown type accepted")
	}
}

func TestJavaProbe(t *testing.T) {
	root := t.TempDir()
	ctx, cleanup := withJavaCache(context.Background(), root)
	defer cleanup()
	data, err := runProcess(ctx, root, nil, "javac", "-version")
	var version int
	if n, _ := fmt.Sscanf(string(data), "javac %d", &version); err != nil || n != 1 || version < 17 {
		t.Skip("needs JDK 17+")
	}
	const path = "src/main/java/shop/Price.java"
	dir := filepath.Join(root, filepath.Dir(path))
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	for file, src := range map[string]string{
		"Rate.java": `package shop; class Rate { static int rate() { return 3; } }`,
		"Price.java": `package shop;
public class Price {
    private int n;
    public void set(int value) { n = value; }
    public int change(int[] values) {
        if (values.length == 0) throw new IllegalArgumentException("private");
        return values[0] += n + Rate.rate();
    }
    public static long echo(long x) { System.out.println("noise"); return x; }
    public static int first(int x) { return x; }
    public static int first(String x) { return x.length(); }
    public static Object opaque() { return new Object(); }
    public static String tag(String value) { return value.equals("é") ? "yes" : value; }
}`,
	} {
		if err := os.WriteFile(filepath.Join(dir, file), []byte(src), 0600); err != nil {
			t.Fatal(err)
		}
	}
	const sample = `package shop; class PriceTest {
    void test() { assertEquals("expected", Price.tag("base only")); Price.tag(readValue()); }
}`
	testDir := filepath.Join(root, "src/test/java/shop")
	if err := os.MkdirAll(testDir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(testDir, "PriceTest.java"), []byte(sample), 0600); err != nil {
		t.Fatal(err)
	}
	ts, err := javaTargets(ctx, root, path, []int{7, 13})
	if err != nil || len(ts) != 2 || ts[0].Name != "Price.change" || ts[1].Name != "Price.tag" {
		t.Fatalf("%v %#v", err, ts)
	}
	if in := ts[1].Inputs[0]; in.Source != "test" || encode(in.Args) != `["base only"]` || ts[1].Inputs[1].Source != "generated" {
		t.Fatal(ts[1])
	}
	// The head's test must never contribute probes.
	headRoot := t.TempDir()
	for _, name := range []string{path, "src/main/java/shop/Rate.java"} {
		src, err := os.ReadFile(filepath.Join(root, name))
		if err != nil {
			t.Fatal(err)
		}
		dst := filepath.Join(headRoot, name)
		if err = os.MkdirAll(filepath.Dir(dst), 0700); err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(dst, src, 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(headRoot, filepath.Dir(path), "PriceTest.java"), []byte(`class PriceTest { void test(){ Price.tag("head only"); } }`), 0600); err != nil {
		t.Fatal(err)
	}
	head, err := javaTargets(ctx, headRoot, path, []int{13})
	if err != nil || len(head) != 1 {
		t.Fatal(head, err)
	}
	for _, in := range head[0].Inputs {
		if in.Source == "test" || encode(in.Args) == `["head only"]` {
			t.Fatal(in)
		}
	}
	run := func(name string, ins ...Input) []Outcome {
		t.Helper()
		got, err := javaRun(ctx, root, Target{Path: path, Name: "Price." + name}, ins)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	change := Input{Args: []any{[]any{1}}}
	got := run("change", Input{Source: "setup", Step: "Price.set", Args: []any{4}}, change)
	if got[0].Kind != "return" || encode(got[1].Value) != "8" || encode(got[1].After) != `[[8]]` {
		t.Fatal(encode(got))
	}
	got = run("change", change, Input{Args: []any{[]any{}}})
	if encode(got[0].Value) != "4" || got[1].Kind != "throw" || got[1].Value != "java.lang.IllegalArgumentException" {
		t.Fatal(encode(got))
	}
	bigint := json.Number("9007199254740993")
	got = run("echo", Input{Args: []any{bigint}}, Input{Args: []any{json.Number("9223372036854775808")}}, Input{Args: []any{"5"}})
	if got[0].Value != bigint || got[1].Kind != "unsupported" || got[2].Kind != "unsupported" {
		t.Fatal(encode(got))
	}
	for name, in := range map[string]Input{"first": {Args: []any{1}}, "opaque": {}, "absent": {}} {
		if got := run(name, in); got[0].Kind != "unsupported" {
			t.Fatal(name, encode(got))
		}
	}
	const text = "é\n\t\x00\"\\"
	if got := run("tag", Input{Args: []any{text}}); got[0].Value != text {
		t.Fatal(encode(got))
	}
}

func TestJavaSandboxPaths(t *testing.T) {
	root := t.TempDir()
	ids := containers{root: strings.Repeat("a", 64)}
	ctx := context.WithValue(context.Background(), sandboxKey{}, ids)
	probe := javaProbe{dir: filepath.Join(root, "ci-kit-java-probe-123")}
	if cp := probe.classPath(ctx); cp != "/tmp/ci-kit-java-probe-123" {
		t.Fatal(cp)
	}
	for _, tool := range []string{"java", "javac"} {
		_, args, err := ids.command(root, tool, []string{"-classpath", probe.classPath(ctx)})
		if err != nil || !slices.Contains(args, tool) || !slices.Contains(args, "/src") || strings.Contains(strings.Join(args, " "), root) {
			t.Fatal(args, err)
		}
	}
}
