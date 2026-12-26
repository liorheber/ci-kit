package chrome

import (
	"context"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

var candidates = []string{
	"/opt/google/chrome/chrome",
	"/usr/bin/google-chrome-stable",
	"/usr/bin/google-chrome",
	"/usr/bin/chromium",
	"/usr/bin/chromium-browser",
	"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
	"/Applications/Chromium.app/Contents/MacOS/Chromium",
	"google-chrome-stable",
	"google-chrome",
	"chromium",
	"chromium-browser",
	"chrome",
}

func Find(explicit string) (string, error) {
	if explicit != "" {
		if resolved, err := resolveBinary(explicit); err == nil {
			return resolved, nil
		}
		return "", fmt.Errorf("chrome path %q was not found", explicit)
	}
	for _, env := range []string{"CI_KIT_CHROME", "CHROME_PATH", "GOOGLE_CHROME_BIN"} {
		if v := strings.TrimSpace(os.Getenv(env)); v != "" {
			if p, err := Find(v); err == nil {
				return p, nil
			}
		}
	}
	for _, c := range candidates {
		if resolved, err := resolveBinary(c); err == nil {
			return resolved, nil
		}
	}
	if runtime.GOOS == "windows" {
		for _, key := range []string{"PROGRAMFILES", "PROGRAMFILES(X86)", "LOCALAPPDATA"} {
			root := os.Getenv(key)
			if root == "" {
				continue
			}
			c := filepath.Join(root, "Google", "Chrome", "Application", "chrome.exe")
			if resolved, err := resolveBinary(c); err == nil {
				return resolved, nil
			}
		}
	}
	return "", fmt.Errorf("Chrome or Chromium was not found. Install Google Chrome or Chromium, or set --chrome-path / CI_KIT_CHROME. visual-diff captures screenshots with the system browser and does not bundle one")
}

func resolveBinary(name string) (string, error) {
	path := name
	if !strings.Contains(name, string(os.PathSeparator)) && !strings.HasPrefix(name, "/") {
		found, err := exec.LookPath(name)
		if err != nil {
			return "", err
		}
		path = found
	}
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		return "", fmt.Errorf("not found")
	}
	if real := unwrap(path); real != "" {
		return real, nil
	}
	return path, nil
}

func unwrap(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	var hdr [2]byte
	if _, err := f.Read(hdr[:]); err != nil || string(hdr[:]) != "#!" {
		return ""
	}
	// Prefer the real Chrome/Chromium ELF next to a wrapper script.
	dir := filepath.Dir(path)
	for _, name := range []string{"chrome", "chromium", "chromium-browser"} {
		cand := filepath.Join(dir, name)
		if st, err := os.Stat(cand); err == nil && !st.IsDir() {
			return cand
		}
	}
	for _, cand := range []string{"/opt/google/chrome/chrome", "/usr/lib/chromium/chromium", "/usr/lib/chromium-browser/chromium-browser"} {
		if st, err := os.Stat(cand); err == nil && !st.IsDir() {
			return cand
		}
	}
	return ""
}

type CaptureOptions struct {
	ChromePath   string
	ResolvedPath string
	URL          string
	OutPath      string
	Width        int
	Height       int
	WaitMS       int
	Timeout      time.Duration
}

func Capture(opt CaptureOptions) error {
	if err := validateCaptureURL(opt.URL); err != nil {
		return err
	}
	bin := opt.ResolvedPath
	if bin == "" {
		var err error
		bin, err = Find(opt.ChromePath)
		if err != nil {
			return err
		}
	}
	if opt.Width <= 0 {
		opt.Width = 1280
	}
	if opt.Height <= 0 {
		opt.Height = 720
	}
	if opt.Timeout <= 0 {
		opt.Timeout = 30 * time.Second
	}
	if err := os.MkdirAll(filepath.Dir(opt.OutPath), 0o755); err != nil {
		return err
	}
	abs, err := filepath.Abs(opt.OutPath)
	if err != nil {
		return err
	}
	if err := os.Remove(abs); err != nil && !os.IsNotExist(err) {
		return err
	}
	profile, err := os.MkdirTemp("", "ci-kit-chrome-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(profile)

	tmpShot := filepath.Join(profile, "capture.png")
	args := buildCaptureArgs(opt, profile, tmpShot)
	ctx, cancel := context.WithTimeout(context.Background(), opt.Timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Dir = profile
	configureCommand(cmd)
	out, err := cmd.CombinedOutput()
	if ctx.Err() == context.DeadlineExceeded {
		return fmt.Errorf("chrome screenshot timed out after %s for %s", opt.Timeout, opt.URL)
	}
	if ctx.Err() != nil {
		return fmt.Errorf("chrome screenshot canceled for %s: %w", opt.URL, ctx.Err())
	}
	if err != nil {
		return fmt.Errorf("chrome screenshot failed: %v: %s", err, truncate(string(out), 400))
	}
	if info, statErr := os.Stat(tmpShot); statErr == nil && !info.IsDir() && info.Size() > 0 {
		return moveFile(tmpShot, abs)
	}
	fallback := filepath.Join(profile, "screenshot.png")
	if info, ferr := os.Stat(fallback); ferr == nil && !info.IsDir() && info.Size() > 0 {
		return moveFile(fallback, abs)
	}
	return fmt.Errorf("chrome did not write %s: %s", abs, truncate(string(out), 400))
}

func buildCaptureArgs(opt CaptureOptions, profile, outPath string) []string {
	wait := opt.WaitMS
	if wait < 0 {
		wait = 0
	}
	budget := wait + 800
	return []string{
		"--headless=new",
		"--disable-gpu",
		"--no-sandbox",
		"--disable-dev-shm-usage",
		"--hide-scrollbars",
		"--no-first-run",
		"--no-default-browser-check",
		"--force-device-scale-factor=1",
		"--user-data-dir=" + profile,
		fmt.Sprintf("--window-size=%d,%d", opt.Width, opt.Height),
		fmt.Sprintf("--virtual-time-budget=%d", budget),
		"--screenshot=" + outPath,
		opt.URL,
	}
}

func moveFile(src, dst string) error {
	if err := os.Rename(src, dst); err == nil {
		return nil
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		_ = os.Remove(dst)
		return err
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(dst)
		return err
	}
	return os.Remove(src)
}

func validateCaptureURL(rawURL string) error {
	if rawURL == "" || strings.TrimSpace(rawURL) != rawURL {
		return fmt.Errorf("invalid capture URL %q", rawURL)
	}
	u, err := url.Parse(rawURL)
	if err != nil {
		return fmt.Errorf("invalid capture URL %q: %w", rawURL, err)
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return fmt.Errorf("unsupported capture URL scheme %q: only http and https are allowed", u.Scheme)
	}
	if u.Host == "" {
		return fmt.Errorf("invalid capture URL %q: host is required", rawURL)
	}
	return nil
}

func truncate(s string, n int) string {
	s = strings.TrimSpace(s)
	if len(s) <= n {
		return s
	}
	return s[:n]
}
