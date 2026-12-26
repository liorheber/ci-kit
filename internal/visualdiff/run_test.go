package visualdiff

import (
	"errors"
	"fmt"
	"image/color"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/liorheber/ci-kit/internal/chrome"
	"github.com/liorheber/ci-kit/internal/pngdiff"
)

func TestDryRunScopesStoriesOnGitDiff(t *testing.T) {
	dir := t.TempDir()
	git(t, dir, "init")
	git(t, dir, "config", "user.email", "dev@example.test")
	git(t, dir, "config", "user.name", "Dev")
	write(t, dir, "src/ui/Button.tsx", "export function Button() { return null }\n")
	write(t, dir, "src/ui/Button.stories.tsx", "import { Button } from './Button'\n")
	write(t, dir, "src/ui/Card.tsx", "export function Card() { return null }\n")
	write(t, dir, "src/ui/Card.stories.tsx", "import { Card } from './Card'\n")
	write(t, dir, "storybook-static/index.json", `{
  "entries": {
    "button--primary": {"type":"story","id":"button--primary","title":"Button","name":"Primary","importPath":"./src/ui/Button.stories.tsx"},
    "card--default": {"type":"story","id":"card--default","title":"Card","name":"Default","importPath":"./src/ui/Card.stories.tsx"}
  }
}`)
	git(t, dir, "add", ".")
	git(t, dir, "commit", "-m", "base")
	git(t, dir, "branch", "-M", "main")
	git(t, dir, "checkout", "-b", "feat")
	write(t, dir, "src/ui/Button.tsx", "export function Button() { return 1 }\n")
	git(t, dir, "add", ".")
	git(t, dir, "commit", "-m", "change button")

	report, err := Run(Options{Cwd: dir, Base: "main", Head: "HEAD", DryRun: true, FailOnNoTargets: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Selected) != 1 || report.Selected[0].ID != "button--primary" {
		t.Fatalf("selected=%#v", report.Selected)
	}

	all, err := Run(Options{Cwd: dir, Base: "main", Head: "HEAD", DryRun: true, All: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(all.Selected) != 2 {
		t.Fatalf("--all selected=%#v", all.Selected)
	}
}

func TestPNGPairIdenticalPasses(t *testing.T) {
	dir := t.TempDir()
	a := filepath.Join(dir, "a.png")
	b := filepath.Join(dir, "b.png")
	bg := color.NRGBA{R: 1, G: 2, B: 3, A: 255}
	if err := pngdiff.WriteSolid(a, 8, 8, bg); err != nil {
		t.Fatal(err)
	}
	if err := pngdiff.WriteSolid(b, 8, 8, bg); err != nil {
		t.Fatal(err)
	}
	report, err := Run(Options{BasePNG: a, HeadPNG: b, OutputDir: filepath.Join(dir, "out"), Threshold: 0.1})
	if err != nil {
		t.Fatal(err)
	}
	if !report.OK || report.Failures != 0 || report.Errors != 0 {
		t.Fatalf("report=%#v", report)
	}
}

func TestDryRunWithoutStorybookIndexSucceeds(t *testing.T) {
	dir := t.TempDir()
	git(t, dir, "init")
	git(t, dir, "config", "user.email", "dev@example.test")
	git(t, dir, "config", "user.name", "Dev")
	write(t, dir, "src/ui/Button.tsx", "export function Button() { return null }\n")
	git(t, dir, "add", ".")
	git(t, dir, "commit", "-m", "base")
	git(t, dir, "branch", "-M", "main")
	git(t, dir, "checkout", "-b", "feat")
	write(t, dir, "src/ui/Button.tsx", "export function Button() { return 1 }\n")
	git(t, dir, "add", ".")
	git(t, dir, "commit", "-m", "change button")

	report, err := Run(Options{Cwd: dir, Base: "main", Head: "HEAD", DryRun: true, FailOnNoTargets: true})
	if err != nil {
		t.Fatal(err)
	}
	if !report.OK || report.Error != "" {
		t.Fatalf("expected dry-run OK without storybook index, got %#v", report)
	}
	if len(report.ChangedUIFiles) != 1 || report.ChangedUIFiles[0] != "src/ui/Button.tsx" {
		t.Fatalf("changed_ui_files=%#v", report.ChangedUIFiles)
	}
	if len(report.Selected) != 0 {
		t.Fatalf("expected 0 selected targets, got %#v", report.Selected)
	}

	nonDry, err := Run(Options{Cwd: dir, Base: "main", Head: "HEAD", DryRun: false, FailOnNoTargets: true})
	if err != nil {
		t.Fatal(err)
	}
	if nonDry.OK || nonDry.Error == "" {
		t.Fatalf("expected non-dry-run FailOnNoTargets error, got %#v", nonDry)
	}
}

func TestTargetRuntimeErrorTrackedSeparately(t *testing.T) {
	falseBin, err := exec.LookPath("false")
	if err != nil {
		t.Skip("false binary not found")
	}
	dir := t.TempDir()
	baseDir := filepath.Join(dir, "base")
	headDir := filepath.Join(dir, "head")
	write(t, baseDir, "iframe.html", "<html><body>base</body></html>")
	write(t, headDir, "iframe.html", "<html><body>head</body></html>")
	git(t, dir, "init")
	git(t, dir, "config", "user.email", "dev@example.test")
	git(t, dir, "config", "user.name", "Dev")
	write(t, dir, "src/ui/Button.tsx", "export const n = 1\n")
	write(t, dir, "index.json", `{"entries":{"button--primary":{"type":"story","id":"button--primary","title":"Button","importPath":"./src/ui/Button.tsx"}}}`)
	git(t, dir, "add", ".")
	git(t, dir, "commit", "-m", "base")
	git(t, dir, "branch", "-M", "main")
	git(t, dir, "checkout", "-b", "feat")
	write(t, dir, "src/ui/Button.tsx", "export const n = 2\n")
	git(t, dir, "add", ".")
	git(t, dir, "commit", "-m", "change")

	report, err := Run(Options{
		Cwd: dir, Base: "main", Head: "HEAD",
		BaseDir: baseDir, HeadDir: headDir, StorybookIndex: "index.json",
		OutputDir: filepath.Join(dir, "out"), ChromePath: falseBin,
		FailOnNoTargets: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if report.OK {
		t.Fatalf("expected report.OK=false, got %#v", report)
	}
	if report.Errors != 1 || report.Failures != 1 {
		t.Fatalf("expected errors=1 failures=1, got errors=%d failures=%d", report.Errors, report.Failures)
	}
	if len(report.Results) != 1 || report.Results[0].Status != "error" {
		t.Fatalf("results=%#v", report.Results)
	}
}

func TestRunConcurrentOrderingConcurrencyAndErrors(t *testing.T) {
	dir := t.TempDir()
	git(t, dir, "init")
	git(t, dir, "config", "user.email", "dev@example.test")
	git(t, dir, "config", "user.name", "Dev")
	write(t, dir, "src/ui/App.tsx", "export const v = 1\n")
	write(t, dir, "storybook-static/index.json", `{
  "entries": {
    "s0--default": {"type":"story","id":"s0--default","title":"S0","name":"Default","importPath":"./src/ui/App.tsx"},
    "s1--default": {"type":"story","id":"s1--default","title":"S1","name":"Default","importPath":"./src/ui/App.tsx"},
    "s2--default": {"type":"story","id":"s2--default","title":"S2","name":"Default","importPath":"./src/ui/App.tsx"},
    "s3--default": {"type":"story","id":"s3--default","title":"S3","name":"Default","importPath":"./src/ui/App.tsx"},
    "s4--default": {"type":"story","id":"s4--default","title":"S4","name":"Default","importPath":"./src/ui/App.tsx"},
    "s5--default": {"type":"story","id":"s5--default","title":"S5","name":"Default","importPath":"./src/ui/App.tsx"}
  }
}`)
	git(t, dir, "add", ".")
	git(t, dir, "commit", "-m", "base")
	git(t, dir, "branch", "-M", "main")
	git(t, dir, "checkout", "-b", "feat")
	write(t, dir, "src/ui/App.tsx", "export const v = 2\n")
	git(t, dir, "add", ".")
	git(t, dir, "commit", "-m", "change")

	origFind := findChromeFunc
	origCapture := captureFunc
	t.Cleanup(func() {
		findChromeFunc = origFind
		captureFunc = origCapture
	})

	const fakeBin = "/fake/resolved/chrome"
	var findCalls atomic.Int32
	findChromeFunc = func(explicit string) (string, error) {
		findCalls.Add(1)
		return fakeBin, nil
	}

	var inFlight atomic.Int32
	var maxInFlight atomic.Int32
	var badResolvedPath atomic.Int32

	green := color.NRGBA{R: 10, G: 200, B: 20, A: 255}
	red := color.NRGBA{R: 220, G: 10, B: 10, A: 255}
	blue := color.NRGBA{R: 10, G: 20, B: 220, A: 255}

	captureFunc = func(opt chrome.CaptureOptions) error {
		if opt.ResolvedPath != fakeBin {
			badResolvedPath.Add(1)
		}
		cur := inFlight.Add(1)
		for {
			prev := maxInFlight.Load()
			if cur <= prev || maxInFlight.CompareAndSwap(prev, cur) {
				break
			}
		}
		defer inFlight.Add(-1)

		isBase := strings.HasPrefix(opt.URL, "http://base.test/")
		switch {
		case strings.Contains(opt.URL, "s0--default"):
			time.Sleep(60 * time.Millisecond)
			return pngdiff.WriteSolid(opt.OutPath, 8, 8, green)
		case strings.Contains(opt.URL, "s1--default"):
			time.Sleep(45 * time.Millisecond)
			if isBase {
				return pngdiff.WriteSolid(opt.OutPath, 8, 8, green)
			}
			return pngdiff.WriteSolid(opt.OutPath, 8, 8, red)
		case strings.Contains(opt.URL, "s2--default"):
			time.Sleep(35 * time.Millisecond)
			if isBase {
				return errors.New("base capture failed")
			}
			return pngdiff.WriteSolid(opt.OutPath, 8, 8, green)
		case strings.Contains(opt.URL, "s3--default"):
			time.Sleep(25 * time.Millisecond)
			if isBase {
				return pngdiff.WriteSolid(opt.OutPath, 8, 8, green)
			}
			return errors.New("head capture failed")
		case strings.Contains(opt.URL, "s4--default"):
			time.Sleep(15 * time.Millisecond)
			if isBase {
				return errors.New("base error preferred")
			}
			return errors.New("head error secondary")
		case strings.Contains(opt.URL, "s5--default"):
			time.Sleep(5 * time.Millisecond)
			return pngdiff.WriteSolid(opt.OutPath, 8, 8, blue)
		default:
			return fmt.Errorf("unexpected URL: %s", opt.URL)
		}
	}

	outDir := filepath.Join(dir, "out")
	report, err := Run(Options{
		Cwd:       dir,
		Base:      "main",
		Head:      "HEAD",
		All:       true,
		BaseURL:   "http://base.test",
		HeadURL:   "http://head.test",
		OutputDir: outDir,
	})
	if err != nil {
		t.Fatal(err)
	}

	if got := findCalls.Load(); got != 1 {
		t.Fatalf("findChromeFunc called %d times, want 1", got)
	}
	if bad := badResolvedPath.Load(); bad != 0 {
		t.Fatalf("captureFunc received unexpected ResolvedPath %d times", bad)
	}
	limit := int32(captureConcurrency())
	if got := maxInFlight.Load(); got > limit {
		t.Fatalf("max in-flight captures = %d, exceeded limit %d", got, limit)
	}
	if limit > 1 && maxInFlight.Load() < 2 {
		t.Fatalf("expected concurrent captures (>1), got max in-flight %d", maxInFlight.Load())
	}

	want := []struct {
		id     string
		status string
		msg    string
		hasDif bool
	}{
		{id: "s0--default", status: "pass", hasDif: true},
		{id: "s1--default", status: "fail", hasDif: true},
		{id: "s2--default", status: "error", msg: "base capture failed", hasDif: false},
		{id: "s3--default", status: "error", msg: "head capture failed", hasDif: false},
		{id: "s4--default", status: "error", msg: "base error preferred", hasDif: false},
		{id: "s5--default", status: "pass", hasDif: true},
	}

	if len(report.Results) != len(want) {
		t.Fatalf("len(Results)=%d, want %d", len(report.Results), len(want))
	}
	for i, w := range want {
		got := report.Results[i]
		if got.ID != w.id || got.ID != report.Selected[i].ID {
			t.Fatalf("result[%d].ID = %q (selected=%q), want %q", i, got.ID, report.Selected[i].ID, w.id)
		}
		if got.Status != w.status {
			t.Fatalf("result[%d] (%s) status = %q, want %q", i, w.id, got.Status, w.status)
		}
		if got.Message != w.msg {
			t.Fatalf("result[%d] (%s) message = %q, want %q", i, w.id, got.Message, w.msg)
		}
		_, statErr := os.Stat(got.DiffPNG)
		if w.hasDif && statErr != nil {
			t.Fatalf("result[%d] (%s) expected diff PNG at %s: %v", i, w.id, got.DiffPNG, statErr)
		}
		if !w.hasDif && !os.IsNotExist(statErr) {
			t.Fatalf("result[%d] (%s) expected diff PNG to be skipped, statErr=%v", i, w.id, statErr)
		}
	}
	if report.Failures != 4 || report.OK {
		t.Fatalf("unexpected summary: failures=%d ok=%v", report.Failures, report.OK)
	}
	if report.Errors != 3 {
		t.Fatalf("expected errors=3, got %d", report.Errors)
	}

	md := Markdown(report)
	lastIdx := -1
	for _, w := range want {
		rowPrefix := fmt.Sprintf("| `%s` | `%s` |", w.id, w.status)
		idx := strings.Index(md, rowPrefix)
		if idx < 0 {
			t.Fatalf("markdown missing row %q:\n%s", rowPrefix, md)
		}
		if idx <= lastIdx {
			t.Fatalf("markdown row %q out of order:\n%s", rowPrefix, md)
		}
		lastIdx = idx
	}
}

func TestJoinURL(t *testing.T) {
	valid := []struct {
		base    string
		urlPath string
		want    string
	}{
		{"http://127.0.0.1:8080", "/iframe.html?id=button--primary&viewMode=story", "http://127.0.0.1:8080/iframe.html?id=button--primary&viewMode=story"},
		{"http://127.0.0.1:8080", "/iframe.html?id=button--primary&viewMode=story#top", "http://127.0.0.1:8080/iframe.html?id=button--primary&viewMode=story#top"},
		{"http://127.0.0.1:8080/", "iframe.html?id=foo", "http://127.0.0.1:8080/iframe.html?id=foo"},
		{"http://127.0.0.1:8080", "iframe.html?id=foo", "http://127.0.0.1:8080/iframe.html?id=foo"},
		{"https://preview.example.test/storybook/", "iframe.html?id=card--default#section", "https://preview.example.test/storybook/iframe.html?id=card--default#section"},
		{"https://preview.example.test", "/", "https://preview.example.test/"},
	}
	for _, tc := range valid {
		got, err := joinURL(tc.base, tc.urlPath)
		if err != nil {
			t.Fatalf("joinURL(%q, %q) unexpected error: %v", tc.base, tc.urlPath, err)
		}
		if got != tc.want {
			t.Fatalf("joinURL(%q, %q) = %q, want %q", tc.base, tc.urlPath, got, tc.want)
		}
	}

	invalid := []struct {
		name    string
		base    string
		urlPath string
	}{
		{"empty path", "http://127.0.0.1:8080", ""},
		{"file scheme", "http://127.0.0.1:8080", "file:///etc/passwd"},
		{"uppercase FILE scheme", "http://127.0.0.1:8080", "FILE:///etc/passwd"},
		{"http scheme", "http://127.0.0.1:8080", "http://127.0.0.1:9999/ssrf"},
		{"https scheme", "http://127.0.0.1:8080", "https://evil.example/ssrf"},
		{"uppercase HTTP scheme", "http://127.0.0.1:8080", "HTTP://evil.example/ssrf"},
		{"data scheme", "http://127.0.0.1:8080", "data:text/html,hi"},
		{"javascript scheme", "http://127.0.0.1:8080", "javascript:alert(1)"},
		{"scheme-relative", "http://127.0.0.1:8080", "//evil.example/path"},
		{"backslash trick", "http://127.0.0.1:8080", `/\evil.example`},
		{"leading whitespace", "http://127.0.0.1:8080", " http://evil.example"},
		{"non-http base", "file:///tmp", "/iframe.html"},
	}
	for _, tc := range invalid {
		t.Run(tc.name, func(t *testing.T) {
			if got, err := joinURL(tc.base, tc.urlPath); err == nil {
				t.Fatalf("joinURL(%q, %q) = %q, expected error", tc.base, tc.urlPath, got)
			}
		})
	}
}

func TestRunRejectsUnsafeFallbackURLAndStoryPaths(t *testing.T) {
	dir := t.TempDir()
	git(t, dir, "init")
	git(t, dir, "config", "user.email", "dev@example.test")
	git(t, dir, "config", "user.name", "Dev")
	write(t, dir, "src/ui/Button.tsx", "export function Button() { return null }\n")
	git(t, dir, "add", ".")
	git(t, dir, "commit", "-m", "base")
	git(t, dir, "branch", "-M", "main")
	git(t, dir, "checkout", "-b", "feat")
	write(t, dir, "src/ui/Button.tsx", "export function Button() { return 1 }\n")
	git(t, dir, "add", ".")
	git(t, dir, "commit", "-m", "change button")

	for _, bad := range []string{
		"file:///etc/passwd",
		"FILE:///etc/passwd",
		"http://127.0.0.1:9999/ssrf",
		"https://evil.example/path",
		"//evil.example/path",
		`/\evil.example`,
	} {
		if _, err := Run(Options{Cwd: dir, Base: "main", Head: "HEAD", DryRun: true, FallbackURL: bad}); err == nil {
			t.Fatalf("expected error for fallback-url %q", bad)
		}
	}

	// Valid relative fallback-url succeeds in dry-run.
	rep, err := Run(Options{Cwd: dir, Base: "main", Head: "HEAD", DryRun: true, FallbackURL: "/iframe.html?id=button--primary#top"})
	if err != nil {
		t.Fatalf("unexpected error for valid fallback-url: %v", err)
	}
	if len(rep.Selected) != 1 || rep.Selected[0].URLPath != "/iframe.html?id=button--primary#top" {
		t.Fatalf("selected=%#v", rep.Selected)
	}

	// Unsafe path in .ci-kit.yml is rejected by Run.
	write(t, dir, ".ci-kit.yml", "version: 1\nvisual_diff:\n  stories:\n    - files: [\"src/ui/Button.tsx\"]\n      paths:\n        - \"file:///etc/passwd\"\n")
	if _, err := Run(Options{Cwd: dir, Base: "main", Head: "HEAD", DryRun: true}); err == nil {
		t.Fatal("expected error for file:// path in .ci-kit.yml")
	}
}

func TestSanitizeDisambiguatesCollidingIDs(t *testing.T) {
	a := sanitize("url:/a/b")
	b := sanitize("url:/a_b")
	if a == b {
		t.Fatalf("expected distinct sanitized names for url:/a/b and url:/a_b, both got %q", a)
	}
	if a != sanitize("url:/a/b") {
		t.Fatalf("expected sanitize to be deterministic, got %q and %q", a, sanitize("url:/a/b"))
	}
	empty := sanitize("")
	target := sanitize("target")
	if empty == target {
		t.Fatalf("expected distinct sanitized names for empty ID and 'target', both got %q", empty)
	}
	if !strings.HasPrefix(empty, "target-") {
		t.Fatalf("expected empty ID to use target prefix, got %q", empty)
	}
}

func TestPNGDiffOptionsPreservesDefaultAATolerance(t *testing.T) {
	got := pngDiffOptions(Options{Threshold: 0.05, IncludeAA: true})
	want := pngdiff.DefaultOptions()
	if got.AATolerance != want.AATolerance || got.AATolerance != 1 {
		t.Fatalf("expected AATolerance=%d, got %d", want.AATolerance, got.AATolerance)
	}
	if got.Threshold != 0.05 || !got.IncludeAA {
		t.Fatalf("unexpected diff options: %+v", got)
	}
}

func TestPNGPairThresholdZeroVsDefault(t *testing.T) {
	dir := t.TempDir()
	a := filepath.Join(dir, "a.png")
	b := filepath.Join(dir, "b.png")
	bg := color.NRGBA{R: 100, G: 100, B: 100, A: 255}
	fg := color.NRGBA{R: 101, G: 100, B: 100, A: 255}
	if err := pngdiff.WriteSolid(a, 8, 8, bg); err != nil {
		t.Fatal(err)
	}
	if err := pngdiff.WritePixel(b, 8, 8, bg, fg, 4, 4); err != nil {
		t.Fatal(err)
	}

	// Zero-value Options (Threshold: 0, ThresholdSet: false) defaults to 0.1 and ignores 1-unit delta.
	repDefault, err := Run(Options{BasePNG: a, HeadPNG: b, OutputDir: filepath.Join(dir, "out-default"), IncludeAA: true})
	if err != nil {
		t.Fatal(err)
	}
	if !repDefault.OK || repDefault.Results[0].DiffPixels != 0 {
		t.Fatalf("expected default threshold 0.1 to pass, got %+v", repDefault.Results)
	}

	// Explicit Threshold: 0 with ThresholdSet: true detects the 1-unit delta.
	repZero, err := Run(Options{BasePNG: a, HeadPNG: b, OutputDir: filepath.Join(dir, "out-zero"), Threshold: 0, ThresholdSet: true, IncludeAA: true})
	if err != nil {
		t.Fatal(err)
	}
	if repZero.OK || repZero.Results[0].DiffPixels != 1 {
		t.Fatalf("expected explicit threshold 0 to detect 1 diff pixel, got %+v", repZero.Results)
	}
}

func TestServeStaticRejectsMissingAndFilePaths(t *testing.T) {
	dir := t.TempDir()
	missing := filepath.Join(dir, "does-not-exist")
	if srv, err := serveStatic(missing); err == nil {
		srv.closeFn()
		t.Fatal("expected error for missing directory")
	}

	filePath := filepath.Join(dir, "not-a-dir.txt")
	if err := os.WriteFile(filePath, []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	if srv, err := serveStatic(filePath); err == nil {
		srv.closeFn()
		t.Fatal("expected error for regular file path")
	}

	// Verify Run fails fast on missing --base-dir before finding Chrome.
	git(t, dir, "init")
	git(t, dir, "config", "user.email", "dev@example.test")
	git(t, dir, "config", "user.name", "Dev")
	write(t, dir, "src/ui/Button.tsx", "export const n = 1\n")
	write(t, dir, "head/iframe.html", "<html><body>head</body></html>")
	write(t, dir, "head/index.json", `{"entries":{"button--primary":{"type":"story","id":"button--primary","title":"Button","importPath":"./src/ui/Button.tsx"}}}`)
	git(t, dir, "add", ".")
	git(t, dir, "commit", "-m", "base")
	git(t, dir, "branch", "-M", "main")
	git(t, dir, "checkout", "-b", "feat")
	write(t, dir, "src/ui/Button.tsx", "export const n = 2\n")
	git(t, dir, "add", ".")
	git(t, dir, "commit", "-m", "change")

	origFind := findChromeFunc
	t.Cleanup(func() { findChromeFunc = origFind })
	var findCalls atomic.Int32
	findChromeFunc = func(explicit string) (string, error) {
		findCalls.Add(1)
		return "/fake/chrome", nil
	}

	_, err := Run(Options{
		Cwd:     dir,
		Base:    "main",
		Head:    "HEAD",
		BaseDir: filepath.Join(dir, "missing-base"),
		HeadDir: filepath.Join(dir, "head"),
	})
	if err == nil {
		t.Fatal("expected Run to fail fast when --base-dir is missing")
	}
	if findCalls.Load() != 0 {
		t.Fatalf("expected findChromeFunc not to be called on missing --base-dir, got %d calls", findCalls.Load())
	}
}

func TestRunRejectsHTTP404And500Targets(t *testing.T) {
	dir := t.TempDir()
	git(t, dir, "init")
	git(t, dir, "config", "user.email", "dev@example.test")
	git(t, dir, "config", "user.name", "Dev")
	write(t, dir, "src/ui/Button.tsx", "export const n = 1\n")
	write(t, dir, "base/index.json", `{"entries":{"button--primary":{"type":"story","id":"button--primary","title":"Button","importPath":"./src/ui/Button.tsx"}}}`)
	write(t, dir, "head/index.json", `{"entries":{"button--primary":{"type":"story","id":"button--primary","title":"Button","importPath":"./src/ui/Button.tsx"}}}`)
	write(t, dir, "head/iframe.html", "<html><body>head</body></html>")
	// Intentionally omit base/iframe.html so static base server returns HTTP 404.
	git(t, dir, "add", ".")
	git(t, dir, "commit", "-m", "base")
	git(t, dir, "branch", "-M", "main")
	git(t, dir, "checkout", "-b", "feat")
	write(t, dir, "src/ui/Button.tsx", "export const n = 2\n")
	git(t, dir, "add", ".")
	git(t, dir, "commit", "-m", "change")

	origFind := findChromeFunc
	origCapture := captureFunc
	t.Cleanup(func() {
		findChromeFunc = origFind
		captureFunc = origCapture
	})
	findChromeFunc = func(explicit string) (string, error) { return "/fake/chrome", nil }
	var captureCalls atomic.Int32
	captureFunc = func(opt chrome.CaptureOptions) error {
		captureCalls.Add(1)
		return pngdiff.WriteSolid(opt.OutPath, 8, 8, color.NRGBA{R: 10, G: 20, B: 30, A: 255})
	}

	report, err := Run(Options{
		Cwd:       dir,
		Base:      "main",
		Head:      "HEAD",
		BaseDir:   filepath.Join(dir, "base"),
		HeadDir:   filepath.Join(dir, "head"),
		OutputDir: filepath.Join(dir, "out-404"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if report.OK || report.Errors != 1 || report.Failures != 1 {
		t.Fatalf("expected 404 error report, got %#v", report)
	}
	if len(report.Results) != 1 || report.Results[0].Status != "error" || !strings.Contains(report.Results[0].Message, "404") {
		t.Fatalf("expected HTTP 404 target error, got %#v", report.Results)
	}
	if captureCalls.Load() != 1 {
		t.Fatalf("expected only head capture to run (base 404 aborted before Chrome), got %d calls", captureCalls.Load())
	}

	// Also verify HTTP 500 on an external --head-url fails closed.
	baseSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/iframe.html" {
			w.WriteHeader(http.StatusOK)
			return
		}
		http.NotFound(w, r)
	}))
	defer baseSrv.Close()
	headSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	}))
	defer headSrv.Close()

	report500, err := Run(Options{
		Cwd:            dir,
		Base:           "main",
		Head:           "HEAD",
		BaseURL:        baseSrv.URL,
		HeadURL:        headSrv.URL,
		StorybookIndex: "head/index.json",
		OutputDir:      filepath.Join(dir, "out-500"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if report500.OK || report500.Errors != 1 {
		t.Fatalf("expected 500 error report, got %#v", report500)
	}
	if len(report500.Results) != 1 || report500.Results[0].Status != "error" || !strings.Contains(report500.Results[0].Message, "500") {
		t.Fatalf("expected HTTP 500 target error, got %#v", report500.Results)
	}
}

func TestRunNewStoryAbsentFromBaseIndex(t *testing.T) {
	dir := t.TempDir()
	git(t, dir, "init")
	git(t, dir, "config", "user.email", "dev@example.test")
	git(t, dir, "config", "user.name", "Dev")
	write(t, dir, "src/ui/Button.tsx", "export const n = 1\n")
	write(t, dir, "base/iframe.html", "<html><body>base</body></html>")
	write(t, dir, "base/index.json", `{
  "entries": {
    "button--primary": {"type":"story","id":"button--primary","title":"Button","name":"Primary","importPath":"./src/ui/Button.tsx"}
  }
}`)
	write(t, dir, "head/iframe.html", "<html><body>head</body></html>")
	write(t, dir, "head/index.json", `{
  "entries": {
    "button--primary": {"type":"story","id":"button--primary","title":"Button","name":"Primary","importPath":"./src/ui/Button.tsx"},
    "card--new": {"type":"story","id":"card--new","title":"Card","name":"New","importPath":"./src/ui/Card.tsx"}
  }
}`)
	git(t, dir, "add", ".")
	git(t, dir, "commit", "-m", "base")
	git(t, dir, "branch", "-M", "main")
	git(t, dir, "checkout", "-b", "feat")
	write(t, dir, "src/ui/Card.tsx", "export const c = 1\n")
	git(t, dir, "add", ".")
	git(t, dir, "commit", "-m", "add card story")

	origFind := findChromeFunc
	origCapture := captureFunc
	t.Cleanup(func() {
		findChromeFunc = origFind
		captureFunc = origCapture
	})
	findChromeFunc = func(explicit string) (string, error) { return "/fake/chrome", nil }
	var baseNewStoryCaptured atomic.Int32
	captureFunc = func(opt chrome.CaptureOptions) error {
		if strings.Contains(opt.URL, "card--new") && strings.HasSuffix(opt.OutPath, ".base.png") {
			baseNewStoryCaptured.Add(1)
		}
		return pngdiff.WriteSolid(opt.OutPath, 8, 8, color.NRGBA{R: 10, G: 200, B: 20, A: 255})
	}

	report, err := Run(Options{
		Cwd:       dir,
		Base:      "main",
		Head:      "HEAD",
		All:       true,
		BaseDir:   filepath.Join(dir, "base"),
		HeadDir:   filepath.Join(dir, "head"),
		OutputDir: filepath.Join(dir, "out"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if baseNewStoryCaptured.Load() != 0 {
		t.Fatalf("expected base screenshot NOT to be captured for new story, got %d", baseNewStoryCaptured.Load())
	}
	if !report.OK || report.Failures != 0 || report.Errors != 0 {
		t.Fatalf("expected OK report with new story, got %#v", report)
	}
	if len(report.Results) != 2 {
		t.Fatalf("expected 2 results, got %#v", report.Results)
	}
	if report.Results[0].ID != "button--primary" || report.Results[0].Status != "pass" {
		t.Fatalf("unexpected button result: %#v", report.Results[0])
	}
	card := report.Results[1]
	if card.ID != "card--new" || card.Status != "new" {
		t.Fatalf("unexpected new story result: %#v", card)
	}
	if card.BasePNG != "" || card.DiffPNG != "" || card.HeadPNG == "" {
		t.Fatalf("expected only HeadPNG for new story, got base=%q head=%q diff=%q", card.BasePNG, card.HeadPNG, card.DiffPNG)
	}
	if _, err := os.Stat(card.HeadPNG); err != nil {
		t.Fatalf("expected HeadPNG to exist for new story: %v", err)
	}
	md := Markdown(report)
	if !strings.Contains(md, "| `card--new` | `new` |") || !strings.Contains(md, "1 new") {
		t.Fatalf("unexpected markdown for new story:\n%s", md)
	}
}

func git(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func write(t *testing.T, dir, rel, body string) {
	t.Helper()
	path := filepath.Join(dir, rel)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}
