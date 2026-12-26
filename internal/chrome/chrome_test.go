package chrome

import (
	"net/http"
	"net/http/httptest"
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

func TestCaptureRejectsNonHTTPSchemes(t *testing.T) {
	dir := t.TempDir()
	out := filepath.Join(dir, "shot.png")
	cases := []string{
		"",
		"file:///etc/passwd",
		"FILE:///etc/passwd",
		"data:text/html,<h1>hi</h1>",
		"javascript:alert(1)",
		"//evil.example/path",
		"/iframe.html?id=foo",
		" http://127.0.0.1:8080/ok",
		"http:///missing-host",
	}
	for _, rawURL := range cases {
		if err := Capture(CaptureOptions{URL: rawURL, OutPath: out, Width: 320, Height: 200}); err == nil {
			t.Fatalf("expected error for URL %q", rawURL)
		}
		if _, err := os.Stat(out); err == nil {
			t.Fatalf("unexpected screenshot written for rejected URL %q", rawURL)
		}
	}
}

func TestCaptureLocalHTTP(t *testing.T) {
	if _, err := Find(""); err != nil {
		t.Skip(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte("<html><body style='background:#123'>hi</body></html>"))
	}))
	defer srv.Close()

	dir := t.TempDir()
	out := filepath.Join(dir, "shot.png")
	if err := Capture(CaptureOptions{URL: srv.URL, OutPath: out, Width: 320, Height: 200, WaitMS: 50}); err != nil {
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
