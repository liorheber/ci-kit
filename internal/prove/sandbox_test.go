package prove

import (
	"context"
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestSandboxArgsAndPaths(t *testing.T) {
	root := t.TempDir()
	id := strings.Repeat("a", 64)
	image := "sha256:" + id
	args := containerArgs(root, image, 90*time.Second)
	for _, want := range []string{"--network=none", "--read-only", "--pull=never", "--cap-drop=ALL", "--user=65532:65532", "--security-opt=no-new-privileges", "type=bind,source=" + root + ",target=/src,readonly", image} {
		if !slices.Contains(args, want) {
			t.Error(want)
		}
	}
	ids := containers{root: id}
	binary := filepath.Join(t.TempDir(), "probe.test")
	_, build, err := ids.command(filepath.Join(root, "pkg"), "go", []string{"test", "-c", "-o", binary})
	if err != nil || !slices.Contains(build, "/src/pkg") || !slices.Contains(build, guestBinary(binary)) {
		t.Fatal(build, err)
	}
	_, run, err := ids.command(root, binary, nil)
	if err != nil || !slices.Contains(run, guestBinary(binary)) {
		t.Fatal(run, err)
	}
	if _, _, err := ids.command(filepath.Dir(root), "python3", nil); err == nil {
		t.Fatal("directory outside snapshot")
	}
	if _, _, err := ids.command(root, "sh", nil); err == nil {
		t.Fatal("arbitrary command")
	}
}
func TestSandboxNeverFallsBack(t *testing.T) {
	ctx := context.WithValue(context.Background(), sandboxKey{}, containers{t.TempDir(): strings.Repeat("a", 64)})
	_, err := runProcess(ctx, t.TempDir(), nil, "python3", "-c", "print(123)")
	if err == nil {
		t.Fatal("ran locally")
	}
	for _, o := range []Options{{Sandbox: "tag"}, {Sandbox: "sha256:" + strings.Repeat("a", 64), Trust: true}, {Sandbox: "sha256:" + strings.Repeat("a", 64), NodeModules: true}} {
		if _, err := Run(o); err == nil || !strings.Contains(err.Error(), "--sandbox") {
			t.Fatal(err)
		}
	}
}
func TestExplorePrioritizesEvidence(t *testing.T) {
	in := Input{Args: []any{json.Number("77"), "tag"}, Kwargs: map[string]any{"active": true}}
	if got := neighbors(in); len(got) == 0 || encode(got[0].Args) != `[76,"tag"]` || encode(in.Args) != `[77,"tag"]` {
		t.Fatal(got)
	}
	small := Change{Before: Outcome{Kind: "return", Value: json.Number("1.0")}, After: Outcome{Kind: "return", Value: json.Number("1.0000000000001")}}
	crash := Change{Before: Outcome{Kind: "return"}, After: Outcome{Kind: "throw"}}
	if reviewPriority(small) <= reviewPriority(crash) {
		t.Fatal("review crash first")
	}
}

func TestDistinctRuntimeImages(t *testing.T) {
	base, head := "sha256:"+strings.Repeat("1", 64), "sha256:"+strings.Repeat("2", 64)
	for _, o := range []Options{{HeadSandbox: head, Trust: true}, {Sandbox: base, HeadSandbox: "latest"}, {HeadSandbox: head, DryRun: true}} {
		if _, err := Run(o); err == nil || !strings.Contains(err.Error(), "--head-sandbox") {
			t.Fatal(err)
		}
	}
	run := comparison{Report: &Report{Base: "base", Head: "head"}, options: Options{Sandbox: base, HeadSandbox: head}}
	cmd := run.replayCommand(Target{Path: "sample.py", Name: "fee"}, Input{Args: []any{1}})
	if !strings.Contains(cmd, "prove --sandbox "+base+" --base base --head head --head-sandbox "+head+" --replay ") || strings.Contains(cmd, "--trust") {
		t.Fatal(cmd)
	}
}
