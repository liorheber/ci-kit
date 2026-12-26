package chrome

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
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

func TestCaptureResolvedPathAndIsolatedFallback(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell script fake browser test is unix-only")
	}
	dir := t.TempDir()
	outDir := filepath.Join(dir, "out")
	script := filepath.Join(dir, "fake-chrome.sh")
	body := `#!/bin/sh
for arg in "$@"; do
  last="$arg"
done
printf '%s' "$last" > screenshot.png
`
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}

	const n = 6
	errs := make([]error, n)
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			url := fmt.Sprintf("https://example.test/shot-%d", idx)
			out := filepath.Join(outDir, fmt.Sprintf("shot-%d.png", idx))
			errs[idx] = Capture(CaptureOptions{
				ChromePath:   "/definitely/not/chrome",
				ResolvedPath: script,
				URL:          url,
				OutPath:      out,
				Width:        320,
				Height:       200,
			})
		}(i)
	}
	wg.Wait()

	for i, err := range errs {
		if err != nil {
			t.Fatalf("capture %d failed: %v", i, err)
		}
		got, err := os.ReadFile(filepath.Join(outDir, fmt.Sprintf("shot-%d.png", i)))
		if err != nil {
			t.Fatalf("read shot %d: %v", i, err)
		}
		want := fmt.Sprintf("https://example.test/shot-%d", i)
		if strings.TrimSpace(string(got)) != want {
			t.Fatalf("shot %d got %q want %q", i, string(got), want)
		}
	}
	if _, err := os.Stat(filepath.Join(outDir, "screenshot.png")); !os.IsNotExist(err) {
		t.Fatalf("expected no leaked screenshot.png in outDir, err=%v", err)
	}
}

func TestCaptureConcurrentRealChrome(t *testing.T) {
	bin, err := Find("")
	if err != nil {
		t.Skip(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte("<html><body style='background:#234'>ok</body></html>"))
	}))
	defer srv.Close()

	dir := t.TempDir()
	outDir := filepath.Join(dir, "out")
	const n = 4
	errs := make([]error, n)
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			out := filepath.Join(outDir, fmt.Sprintf("shot-%d.png", idx))
			errs[idx] = Capture(CaptureOptions{
				ResolvedPath: bin,
				URL:          srv.URL,
				OutPath:      out,
				Width:        320,
				Height:       200,
				WaitMS:       20,
			})
		}(i)
	}
	wg.Wait()

	for i, err := range errs {
		if err != nil {
			t.Fatalf("capture %d failed: %v", i, err)
		}
		info, err := os.Stat(filepath.Join(outDir, fmt.Sprintf("shot-%d.png", i)))
		if err != nil {
			t.Fatalf("stat shot %d: %v", i, err)
		}
		if info.Size() < 50 {
			t.Fatalf("shot %d too small: %d", i, info.Size())
		}
	}
}

func TestBuildCaptureArgsIncludesScaleFactor(t *testing.T) {
	args := buildCaptureArgs(CaptureOptions{
		URL:    "http://127.0.0.1:8080/iframe.html?id=button--primary",
		Width:  1280,
		Height: 720,
		WaitMS: 100,
	}, "/tmp/profile", "/tmp/profile/capture.png")

	found := false
	for _, arg := range args {
		if arg == "--force-device-scale-factor=1" {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected --force-device-scale-factor=1 in args: %v", args)
	}
}

func TestCaptureStaleFilesDoNotMaskFailure(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell script fake browser test is unix-only")
	}
	dir := t.TempDir()
	outDir := filepath.Join(dir, "out")
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(outDir, "shot.png")
	if err := os.WriteFile(out, []byte("stale-out-png"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outDir, "screenshot.png"), []byte("stale-fallback-png"), 0o644); err != nil {
		t.Fatal(err)
	}

	script := filepath.Join(dir, "fail-chrome.sh")
	body := `#!/bin/sh
for arg in "$@"; do
  case "$arg" in
    --screenshot=*)
      printf 'partial' > "${arg#--screenshot=}"
      ;;
  esac
done
printf 'partial-fallback' > screenshot.png
echo "simulated crash" >&2
exit 1
`
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}

	err := Capture(CaptureOptions{
		ResolvedPath: script,
		URL:          "http://127.0.0.1:8080/fail",
		OutPath:      out,
		Width:        320,
		Height:       200,
	})
	if err == nil {
		t.Fatal("expected error on non-zero exit despite stale OutPath and screenshot.png")
	}
	if _, statErr := os.Stat(out); !os.IsNotExist(statErr) {
		t.Fatalf("expected stale OutPath to be removed and not replaced on failure, statErr=%v", statErr)
	}
}

func TestCaptureStaleFilesDoNotMaskTimeout(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell script fake browser test is unix-only")
	}
	dir := t.TempDir()
	outDir := filepath.Join(dir, "out")
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(outDir, "shot.png")
	if err := os.WriteFile(out, []byte("stale-out-png"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outDir, "screenshot.png"), []byte("stale-fallback-png"), 0o644); err != nil {
		t.Fatal(err)
	}

	script := filepath.Join(dir, "slow-chrome.sh")
	body := `#!/bin/sh
for arg in "$@"; do
  case "$arg" in
    --screenshot=*)
      printf 'partial' > "${arg#--screenshot=}"
      ;;
  esac
done
printf 'partial-fallback' > screenshot.png
sleep 10
`
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}

	err := Capture(CaptureOptions{
		ResolvedPath: script,
		URL:          "http://127.0.0.1:8080/timeout",
		OutPath:      out,
		Width:        320,
		Height:       200,
		Timeout:      200 * time.Millisecond,
	})
	if err == nil || !strings.Contains(err.Error(), "timed out") {
		t.Fatalf("expected timeout error despite stale files, got %v", err)
	}
	if _, statErr := os.Stat(out); !os.IsNotExist(statErr) {
		t.Fatalf("expected stale OutPath to be removed and not replaced on timeout, statErr=%v", statErr)
	}
}
