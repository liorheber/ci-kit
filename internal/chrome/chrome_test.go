package chrome

import (
	"os"
	"path/filepath"
	"testing"
)

func TestFindChrome(t *testing.T) {
	path, err := Find("")
	if err != nil {
		t.Skip("chrome not installed: ", err)
	}
	if path == "" {
		t.Fatal("empty chrome path")
	}
}

func TestFindMissingExplicit(t *testing.T) {
	if _, err := Find("/definitely/not/chrome"); err == nil {
		t.Fatal("expected error")
	}
}

func TestCaptureLocalHTML(t *testing.T) {
	if _, err := Find(""); err != nil {
		t.Skip(err)
	}
	dir := t.TempDir()
	html := filepath.Join(dir, "page.html")
	if err := os.WriteFile(html, []byte("<html><body style='background:#123'>hi</body></html>"), 0o644); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "shot.png")
	if err := Capture(CaptureOptions{URL: "file://" + html, OutPath: out, Width: 320, Height: 200, WaitMS: 50}); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(out)
	if err != nil {
		t.Fatal(err)
	}
	if info.Size() < 50 {
		t.Fatalf("screenshot too small: %d", info.Size())
	}
}
