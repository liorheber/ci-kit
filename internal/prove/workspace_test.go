package prove

import (
	"context"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func TestLegacyGoWorkspace(t *testing.T) {
	for _, prefix := range []string{"../other", "a/../other", "in valid", "//absolute", "a/$x", "x\\y", "x;hello", "a//b", "a/.", "-a", "a/b.", "a/$(id)"} {
		if validatePrefix(prefix) == nil {
			t.Fatalf("accepted prefix %q", prefix)
		}
	}
	prefix := "example.org/app/v2"
	if err := validatePrefix(prefix); err != nil {
		t.Fatal(err)
	}
	ctx, roots, err := workspaceRoots(context.Background(), t.TempDir(), prefix)
	if err != nil {
		t.Fatal(err)
	}
	if goWorkspace(ctx, roots[0]) == goWorkspace(ctx, roots[1]) || goWorkspace(ctx, roots[2]) == "" {
		t.Fatal("snapshots share Go workspace")
	}
	point := mountPoint(ctx)
	if point != "/gopath/src/"+prefix {
		t.Fatal(point)
	}
	args := containerArgsAt(roots[0], "test", time.Minute, point)
	if !slices.Contains(args, "type=bind,source="+roots[0]+",target="+point+",readonly") {
		t.Fatal(args)
	}
	ids := containers{roots[0]: "id"}
	_, args, err = ids.commandAt(filepath.Join(roots[0], "pkg"), "go", []string{"test", "."}, point)
	if err != nil || !slices.Contains(args, "--env=GO111MODULE=off") || !slices.Contains(args, "--env=GOPATH=/gopath:/opt/prove-gopath") || !slices.Contains(args, point+"/pkg") {
		t.Fatal(args, err)
	}
}
