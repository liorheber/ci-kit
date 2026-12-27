package prove

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Exercise actual Docker when a local image has been explicitly supplied.
// This never pulls a runtime image or needs external project code.
func TestProveDockerOptional(t *testing.T) {
	image := os.Getenv("CI_KIT_PROVE_TEST_IMAGE")
	if image == "" {
		t.Skip("set CI_KIT_PROVE_TEST_IMAGE to a local Python runtime image ID")
	}
	if !imageID.MatchString(image) {
		t.Fatal("expected sha256 image ID")
	}
	roots := [2]string{t.TempDir(), t.TempDir()}
	for _, root := range roots {
		if err := os.WriteFile(filepath.Join(root, "sample.py"), []byte("import os\ndef f(): return os.getuid()\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	ctx, cleanup, err := startSandboxes(ctx, roots[:], []string{image, image}, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	results, why := pair(ctx, roots, Target{Path: "sample.py", Name: "f"}, []Input{{Args: []any{}}})
	if why != "" || encode(results[0][0].Value) != "65532" || encode(results[1][0].Value) != "65532" {
		t.Fatal(results, why)
	}
}
