package prove

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/liorheber/ci-kit/internal/gitx"
)

func TestDiscoverProject(t *testing.T) {
	root := t.TempDir()
	git := func(args ...string) {
		t.Helper()
		if _, err := gitx.Run(root, args...); err != nil {
			t.Fatal(err)
		}
	}
	git("init", "-q")
	write := func(name string) {
		writeExcerptFile(t, root, name, "do not import or print me")
	}
	files := []string{"svc/src/lib/cart.py", "ui/src/tax.js", "pkg/api.go", "service/src/main/java/shop/Cart.java"}
	for _, name := range append(files, "svc/pyproject.toml", "svc/uv.lock", "svc/tests/test_cart.py",
		"svc/tests/test;echo.py", "other/pyproject.toml", "other/test_unrelated.py", "svc/test_a;b.py",
		"ui/package.json", "ui/yarn.lock", "ui/examples/run.cjs", "ui/examples/esm.mjs",
		"ui/node_modules/dep/examples/test.cjs", "go.mod", "go.sum", "pkg/api_test.go", "other/api_test.go",
		"service/pom.xml", "vendor/modules.txt") {
		write(name)
	}
	if err := os.Symlink("../tests/test_cart.py", filepath.Join(root, "svc", "test_link.py")); err != nil {
		t.Skip("symlinks unavailable")
	}
	commit := func() {
		git("add", ".")
		git("-c", "user.name=Test", "-c", "user.email=test@example.invalid", "-c", "commit.gpgsign=false", "commit", "-qm", "example")
	}
	commit()
	git("rm", "-q", "svc/uv.lock", "svc/tests/test_cart.py", "pkg/api_test.go", "ui/examples/run.cjs")
	write("svc/requirements.txt")
	write("svc/test_new.py")
	commit()
	write("svc/test_dirty.py")
	write("package-lock.json")
	expected := &ProjectPlan{
		Manifests:   []string{"go.mod", "service/pom.xml", "svc/pyproject.toml", "ui/package.json"},
		Lockfiles:   []string{"go.sum", "svc/uv.lock", "ui/yarn.lock", "vendor/modules.txt"},
		SourceRoots: []string{".", "service/src/main/java", "svc/src", "ui/src"},
		Workloads:   []string{"go:pkg", "pytest:svc/tests", "ui/examples/esm.mjs", "ui/examples/run.cjs"},
	}
	check := func(ref string) {
		t.Helper()
		plan := discoverProject(context.Background(), root, ref, files)
		if !reflect.DeepEqual(plan, expected) {
			t.Fatalf("%s: got %+v, want %+v", ref, plan, expected)
		}
		for _, record := range plan.Workloads {
			if err := validateRecording(Options{Record: record}); err != nil {
				t.Fatal(err)
			}
		}
	}
	check("HEAD^")
	expected.Manifests = []string{"go.mod", "service/pom.xml", "svc/pyproject.toml", "svc/requirements.txt", "ui/package.json"}
	expected.Lockfiles = []string{"go.sum", "ui/yarn.lock", "vendor/modules.txt"}
	expected.Workloads = []string{"pytest:svc/test_new.py", "ui/examples/esm.mjs"}
	check("HEAD")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if !discoverProject(ctx, root, "HEAD", files).Truncated {
		t.Fatal("incomplete discovery not reported")
	}
}

func TestProjectBudget(t *testing.T) {
	tree := map[string]bool{"lib.py": true}
	for i := 0; i < 80; i++ {
		tree[fmt.Sprintf("test_%02d.py", i)] = true
	}
	var plan ProjectPlan
	plan.collect(tree, []string{"lib.py"})
	if !plan.Truncated || len(plan.Workloads) != 64 || plan.Workloads[63] != "pytest:test_63.py" {
		t.Fatalf("unexpected workload budget: %+v", plan)
	}
}
