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

func writeExecutable(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o755); err != nil {
		t.Fatal(err)
	}
}

func TestFindEnvAndFallbackErrors(t *testing.T) {
	dir := t.TempDir()
	fakeBin := filepath.Join(dir, "fake-browser")
	writeExecutable(t, fakeBin, "ELF-placeholder")

	// Explicit path found.
	got, err := Find(fakeBin)
	if err != nil || got != fakeBin {
		t.Fatalf("Find(explicit) = (%q, %v), want (%q, nil)", got, err, fakeBin)
	}

	// Env var fallback: invalid CI_KIT_CHROME falls through to CHROME_PATH.
	t.Setenv("CI_KIT_CHROME", filepath.Join(dir, "does-not-exist"))
	t.Setenv("CHROME_PATH", fakeBin)
	t.Setenv("GOOGLE_CHROME_BIN", "")
	got, err = Find("")
	if err != nil || got != fakeBin {
		t.Fatalf("Find(env) = (%q, %v), want (%q, nil)", got, err, fakeBin)
	}

	// All env vars invalid and no candidates available returns helpful error.
	origCandidates := candidates
	t.Cleanup(func() { candidates = origCandidates })
	candidates = []string{filepath.Join(dir, "missing-candidate")}
	t.Setenv("CI_KIT_CHROME", "")
	t.Setenv("CHROME_PATH", "")
	t.Setenv("GOOGLE_CHROME_BIN", "")
	if _, err := Find(""); err == nil || !strings.Contains(err.Error(), "Chrome or Chromium was not found") {
		t.Fatalf("expected not-found error, got %v", err)
	}
}

func TestResolveBinaryAndUnwrap(t *testing.T) {
	dir := t.TempDir()

	// Directory should be rejected.
	if _, err := resolveBinary(dir); err == nil {
		t.Fatal("expected error for directory path")
	}

	// Regular binary resolved directly and via PATH lookup.
	binName := "fake-chrome-bin"
	binPath := filepath.Join(dir, binName)
	writeExecutable(t, binPath, "not-a-shebang-binary")

	if got, err := resolveBinary(binPath); err != nil || got != binPath {
		t.Fatalf("resolveBinary(path) = (%q, %v), want (%q, nil)", got, err, binPath)
	}
	t.Setenv("PATH", dir)
	if got, err := resolveBinary(binName); err != nil || got != binPath {
		t.Fatalf("resolveBinary(PATH) = (%q, %v), want (%q, nil)", got, err, binPath)
	}
	if _, err := resolveBinary("definitely-not-on-path"); err == nil {
		t.Fatal("expected error for missing bare binary name")
	}

	// unwrap returns empty for missing or non-shebang files.
	if got := unwrap(filepath.Join(dir, "missing")); got != "" {
		t.Fatalf("unwrap(missing) = %q, want empty", got)
	}
	if got := unwrap(binPath); got != "" {
		t.Fatalf("unwrap(non-shebang) = %q, want empty", got)
	}

	// Shebang wrapper unwraps to sibling binary, skipping directories with the same name.
	wrapDir := t.TempDir()
	wrapper := filepath.Join(wrapDir, "google-chrome")
	writeExecutable(t, wrapper, "#!/bin/sh\nexec \"$0\"\n")
	if err := os.Mkdir(filepath.Join(wrapDir, "chrome"), 0o755); err != nil {
		t.Fatal(err)
	}
	sibling := filepath.Join(wrapDir, "chromium")
	writeExecutable(t, sibling, "ELF-binary")

	if got, err := resolveBinary(wrapper); err != nil || got != sibling {
		t.Fatalf("resolveBinary(wrapper) = (%q, %v), want (%q, nil)", got, err, sibling)
	}
}

func TestTruncate(t *testing.T) {
	if got := truncate("  short  ", 10); got != "short" {
		t.Fatalf("truncate(short) = %q, want %q", got, "short")
	}
	if got := truncate("exact", 5); got != "exact" {
		t.Fatalf("truncate(exact) = %q, want %q", got, "exact")
	}
	if got := truncate("  abcdef  ", 4); got != "abcd" {
		t.Fatalf("truncate(long) = %q, want %q", got, "abcd")
	}
}

func TestCaptureDirectAndErrorPaths(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell script stub tests are unix-only")
	}
	dir := t.TempDir()

	// 1. Direct --screenshot=<abs> write with default dimensions/timeout and negative WaitMS.
	directStub := filepath.Join(dir, "direct-chrome.sh")
	writeExecutable(t, directStub, `#!/bin/sh
for arg in "$@"; do
  case "$arg" in
    --screenshot=*)
      out="${arg#--screenshot=}"
      printf 'PNGDATA' > "$out"
      ;;
  esac
done
`)
	outPath := filepath.Join(dir, "nested", "direct.png")
	if err := Capture(CaptureOptions{
		ResolvedPath: directStub,
		URL:          "https://example.test/ok",
		OutPath:      outPath,
		WaitMS:       -5,
	}); err != nil {
		t.Fatalf("Capture(direct) failed: %v", err)
	}
	if raw, err := os.ReadFile(outPath); err != nil || string(raw) != "PNGDATA" {
		t.Fatalf("direct screenshot = (%q, %v), want PNGDATA", string(raw), err)
	}

	// 2. Missing ChromePath when ResolvedPath is empty returns Find error.
	if err := Capture(CaptureOptions{
		ChromePath: filepath.Join(dir, "no-such-chrome"),
		URL:        "https://example.test/missing-bin",
		OutPath:    filepath.Join(dir, "never.png"),
	}); err == nil || !strings.Contains(err.Error(), "was not found") {
		t.Fatalf("expected not-found error, got %v", err)
	}

	// 3. Timeout error path.
	slowStub := filepath.Join(dir, "slow-chrome.sh")
	writeExecutable(t, slowStub, "#!/bin/sh\nsleep 2\n")
	err := Capture(CaptureOptions{
		ResolvedPath: slowStub,
		URL:          "https://example.test/slow",
		OutPath:      filepath.Join(dir, "timeout.png"),
		Timeout:      100 * time.Millisecond,
	})
	if err == nil || !strings.Contains(err.Error(), "chrome screenshot timed out") {
		t.Fatalf("expected timeout error, got %v", err)
	}

	// 4. Non-zero exit error path (also exercises truncate on >400 byte output).
	failStub := filepath.Join(dir, "fail-chrome.sh")
	longMsg := strings.Repeat("E", 500)
	writeExecutable(t, failStub, fmt.Sprintf("#!/bin/sh\nprintf '%%s\\n' '%s' >&2\nexit 1\n", longMsg))
	err = Capture(CaptureOptions{
		ResolvedPath: failStub,
		URL:          "https://example.test/fail",
		OutPath:      filepath.Join(dir, "fail.png"),
		Timeout:      5 * time.Second,
	})
	if err == nil || !strings.Contains(err.Error(), "chrome screenshot failed:") {
		t.Fatalf("expected non-zero exit error, got %v", err)
	}
	if len(err.Error()) > 500 {
		t.Fatalf("expected truncated error output, got len=%d: %q", len(err.Error()), err.Error())
	}

	// 5. Missing screenshot error path (exit 0 without writing any file).
	noopStub := filepath.Join(dir, "noop-chrome.sh")
	writeExecutable(t, noopStub, "#!/bin/sh\necho 'did nothing'\nexit 0\n")
	err = Capture(CaptureOptions{
		ResolvedPath: noopStub,
		URL:          "https://example.test/noop",
		OutPath:      filepath.Join(dir, "noop.png"),
		Timeout:      5 * time.Second,
	})
	if err == nil || !strings.Contains(err.Error(), "chrome did not write") || !strings.Contains(err.Error(), "did nothing") {
		t.Fatalf("expected missing-screenshot error, got %v", err)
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
