package visualdiff

import (
	"crypto/sha256"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/liorheber/ci-kit/internal/chrome"
	"github.com/liorheber/ci-kit/internal/config"
	"github.com/liorheber/ci-kit/internal/githubx"
	"github.com/liorheber/ci-kit/internal/gitx"
	"github.com/liorheber/ci-kit/internal/globx"
	"github.com/liorheber/ci-kit/internal/pngdiff"
)

var (
	findChromeFunc = chrome.Find
	captureFunc    = chrome.Capture
)

type Options struct {
	Cwd             string
	Base            string
	Head            string
	All             bool
	BaseDir         string
	HeadDir         string
	BaseURL         string
	HeadURL         string
	BasePNG         string
	HeadPNG         string
	StorybookIndex  string
	ConfigPath      string
	UIGlobs         []string
	FallbackURL     string
	Threshold       float64
	ThresholdSet    bool
	MaxDiffPixels   int
	MaxDiffRatio    float64
	IncludeAA       bool
	ViewportWidth   int
	ViewportHeight  int
	WaitMS          int
	MaxStories      int
	OutputDir       string
	FailOnDiff      bool
	FailOnNoTargets bool
	DryRun          bool
	ChromePath      string
	Comment         bool
	Token           string
	JSON            bool
}

type TargetResult struct {
	ID            string  `json:"id"`
	Title         string  `json:"title"`
	Status        string  `json:"status"`
	DiffPixels    int     `json:"diff_pixels"`
	TotalPixels   int     `json:"total_pixels"`
	MismatchRatio float64 `json:"mismatch_ratio"`
	BasePNG       string  `json:"base_png,omitempty"`
	HeadPNG       string  `json:"head_png,omitempty"`
	DiffPNG       string  `json:"diff_png,omitempty"`
	Message       string  `json:"message,omitempty"`
}

type Report struct {
	OK             bool           `json:"ok"`
	Command        string         `json:"command"`
	Base           string         `json:"base"`
	Head           string         `json:"head"`
	ChangedFiles   []string       `json:"changed_files"`
	ChangedUIFiles []string       `json:"changed_ui_files"`
	Selected       []StoryTarget  `json:"selected"`
	Results        []TargetResult `json:"results"`
	Failures       int            `json:"failures"`
	Errors         int            `json:"errors,omitempty"`
	OutputDir      string         `json:"output_dir"`
	Comment        string         `json:"comment,omitempty"`
	Error          string         `json:"error,omitempty"`
}

func Run(opt Options) (Report, error) {
	if opt.Cwd == "" {
		opt.Cwd = "."
	}
	if opt.Base == "" {
		opt.Base = "origin/main"
	}
	if opt.Head == "" {
		opt.Head = "HEAD"
	}
	if opt.Threshold < 0 || (opt.Threshold == 0 && !opt.ThresholdSet) {
		opt.Threshold = 0.1
	}
	if opt.ViewportWidth == 0 {
		opt.ViewportWidth = 1280
	}
	if opt.ViewportHeight == 0 {
		opt.ViewportHeight = 720
	}
	if opt.MaxStories == 0 {
		opt.MaxStories = 40
	}
	if opt.OutputDir == "" {
		opt.OutputDir = ".visual-diff"
	}
	if !filepath.IsAbs(opt.OutputDir) {
		opt.OutputDir = filepath.Join(opt.Cwd, opt.OutputDir)
	}

	report := Report{
		Command:        "visual-diff",
		OutputDir:      opt.OutputDir,
		ChangedFiles:   []string{},
		ChangedUIFiles: []string{},
		Selected:       []StoryTarget{},
		Results:        []TargetResult{},
	}

	// Direct PNG compare path: no git or Chrome required.
	if opt.BasePNG != "" && opt.HeadPNG != "" {
		return runPNGPair(opt, report)
	}

	headSHA, err := gitx.ResolveSHA(opt.Cwd, opt.Head)
	if err != nil {
		return report, fmt.Errorf("resolve head %s: %w", opt.Head, err)
	}
	baseSHA, err := gitx.ResolveSHA(opt.Cwd, opt.Base)
	if err != nil {
		return report, fmt.Errorf("resolve base %s: %w", opt.Base, err)
	}
	if mb, err := gitx.MergeBase(opt.Cwd, baseSHA, headSHA); err == nil {
		baseSHA = mb
	}
	report.Base = baseSHA
	report.Head = headSHA

	changed, err := gitx.ListChangedFiles(opt.Cwd, baseSHA, headSHA)
	if err != nil {
		return report, err
	}
	cfg, _, err := config.Load(opt.Cwd, opt.ConfigPath)
	if err != nil {
		return report, err
	}
	uiGlobs := opt.UIGlobs
	if len(uiGlobs) == 0 {
		uiGlobs = cfg.Visual.UIGlobs
	}
	if len(uiGlobs) == 0 {
		uiGlobs = []string{"**/*.tsx", "**/*.jsx", "**/*.vue", "**/*.svelte", "**/*.css", "**/*.scss"}
	}

	var changedPaths []string
	var changedUI []string
	for _, f := range changed {
		changedPaths = append(changedPaths, f.Path)
		report.ChangedFiles = append(report.ChangedFiles, f.Path)
		if f.Status != gitx.StatusDeleted && globx.MatchAny(f.Path, uiGlobs) {
			changedUI = append(changedUI, f.Path)
		}
	}
	report.ChangedUIFiles = changedUI

	indexPath := firstExisting(opt.Cwd, append([]string{opt.StorybookIndex}, indexCandidates(opt)...)...)
	var stories []StoryTarget
	if indexPath != "" {
		stories, err = LoadStorybookIndex(indexPath)
		if err != nil {
			return report, fmt.Errorf("storybook index: %w", err)
		}
	}

	targets := SelectTargets(SelectOptions{
		ChangedFiles: changedPaths,
		UIGlobs:      uiGlobs,
		Stories:      stories,
		Mapping:      cfg.Visual,
		All:          opt.All,
		RepoRoot:     opt.Cwd,
	})
	if opt.FallbackURL != "" {
		if err := config.ValidateRelativeURLPath(opt.FallbackURL); err != nil {
			return report, fmt.Errorf("invalid fallback-url %q: %w", opt.FallbackURL, err)
		}
	}
	if len(targets) == 0 && opt.FallbackURL != "" {
		targets = []StoryTarget{{ID: "fallback", Title: opt.FallbackURL, Name: opt.FallbackURL, URLPath: opt.FallbackURL}}
	}
	if len(targets) > opt.MaxStories {
		targets = targets[:opt.MaxStories]
	}
	if targets == nil {
		targets = []StoryTarget{}
	}
	report.Selected = targets

	if opt.DryRun {
		report.OK = true
		return report, nil
	}

	if opt.FailOnNoTargets && len(changedUI) > 0 && len(targets) == 0 {
		report.OK = false
		report.Error = "changed UI files but no matching stories or URLs"
		return report, nil
	}

	if err := os.MkdirAll(opt.OutputDir, 0o755); err != nil {
		return report, err
	}

	baseURL, headURL, closers, err := resolveServers(opt)
	if err != nil {
		return report, err
	}
	defer func() {
		for _, c := range closers {
			c()
		}
	}()

	if len(targets) > 0 && (baseURL == "" || headURL == "") {
		return report, fmt.Errorf("provide --head-url and --base-url, --head-dir and --base-dir, or --base-png and --head-png")
	}

	chromeBin := ""
	if len(targets) > 0 {
		chromeBin, err = findChromeFunc(opt.ChromePath)
		if err != nil {
			return report, err
		}
	}

	if len(targets) > 0 {
		results := make([]TargetResult, len(targets))
		sem := make(chan struct{}, captureConcurrency())
		var wg sync.WaitGroup
		for i, target := range targets {
			wg.Add(1)
			go func(idx int, target StoryTarget) {
				defer wg.Done()
				results[idx] = captureAndDiffTarget(target, opt, chromeBin, baseURL, headURL, sem)
			}(i, target)
		}
		wg.Wait()
		report.Results = results
	}

	failures := 0
	errors := 0
	for _, r := range report.Results {
		if r.Status == "error" {
			errors++
		}
		if r.Status != "pass" {
			failures++
		}
	}
	report.Failures = failures
	report.Errors = errors
	report.OK = failures == 0 && errors == 0
	if opt.Comment {
		md := githubx.WrapSticky("visual-diff", Markdown(report))
		report.Comment = githubx.MaybeComment("visual-diff", md, opt.Token)
	}
	return report, nil
}

func captureConcurrency() int {
	n := runtime.GOMAXPROCS(0)
	if n < 1 {
		return 1
	}
	if n > 4 {
		return 4
	}
	return n
}

func captureAndDiffTarget(target StoryTarget, opt Options, chromeBin, baseURL, headURL string, sem chan struct{}) TargetResult {
	safe := sanitize(target.ID)
	baseShot := filepath.Join(opt.OutputDir, safe+".base.png")
	headShot := filepath.Join(opt.OutputDir, safe+".head.png")
	diffShot := filepath.Join(opt.OutputDir, safe+".diff.png")
	result := TargetResult{ID: target.ID, Title: target.Title, BasePNG: baseShot, HeadPNG: headShot, DiffPNG: diffShot}

	baseTargetURL, err := joinURL(baseURL, target.URLPath)
	if err != nil {
		result.Status = "error"
		result.Message = err.Error()
		return result
	}
	headTargetURL, err := joinURL(headURL, target.URLPath)
	if err != nil {
		result.Status = "error"
		result.Message = err.Error()
		return result
	}

	var baseErr, headErr error
	var captureWG sync.WaitGroup
	captureWG.Add(2)

	go func() {
		defer captureWG.Done()
		sem <- struct{}{}
		defer func() { <-sem }()
		baseErr = captureFunc(chrome.CaptureOptions{
			ChromePath:   opt.ChromePath,
			ResolvedPath: chromeBin,
			URL:          baseTargetURL,
			OutPath:      baseShot,
			Width:        opt.ViewportWidth,
			Height:       opt.ViewportHeight,
			WaitMS:       opt.WaitMS,
		})
	}()

	go func() {
		defer captureWG.Done()
		sem <- struct{}{}
		defer func() { <-sem }()
		headErr = captureFunc(chrome.CaptureOptions{
			ChromePath:   opt.ChromePath,
			ResolvedPath: chromeBin,
			URL:          headTargetURL,
			OutPath:      headShot,
			Width:        opt.ViewportWidth,
			Height:       opt.ViewportHeight,
			WaitMS:       opt.WaitMS,
		})
	}()

	captureWG.Wait()

	if baseErr != nil {
		result.Status = "error"
		result.Message = baseErr.Error()
		return result
	}
	if headErr != nil {
		result.Status = "error"
		result.Message = headErr.Error()
		return result
	}

	diff, err := pngdiff.DiffFiles(baseShot, headShot, diffShot, pngDiffOptions(opt))
	if err != nil {
		result.Status = "error"
		result.Message = err.Error()
		return result
	}
	result.DiffPixels = diff.DiffPixels
	result.TotalPixels = diff.TotalPixels
	result.MismatchRatio = diff.MismatchRatio
	if exceeds(diff.DiffPixels, diff.MismatchRatio, opt.MaxDiffPixels, opt.MaxDiffRatio) {
		result.Status = "fail"
	} else {
		result.Status = "pass"
	}
	return result
}

func runPNGPair(opt Options, report Report) (Report, error) {
	if err := os.MkdirAll(opt.OutputDir, 0o755); err != nil {
		return report, err
	}
	diffShot := filepath.Join(opt.OutputDir, "pair.diff.png")
	diff, err := pngdiff.DiffFiles(opt.BasePNG, opt.HeadPNG, diffShot, pngDiffOptions(opt))
	if err != nil {
		return report, err
	}
	status := "pass"
	if exceeds(diff.DiffPixels, diff.MismatchRatio, opt.MaxDiffPixels, opt.MaxDiffRatio) {
		status = "fail"
	}
	report.Results = []TargetResult{{
		ID: "png-pair", Title: "png-pair", Status: status,
		DiffPixels: diff.DiffPixels, TotalPixels: diff.TotalPixels, MismatchRatio: diff.MismatchRatio,
		BasePNG: opt.BasePNG, HeadPNG: opt.HeadPNG, DiffPNG: diffShot,
	}}
	if status != "pass" {
		report.Failures = 1
	}
	report.OK = status == "pass"
	report.Selected = []StoryTarget{{ID: "png-pair", Title: "png-pair", Name: "png-pair"}}
	return report, nil
}

func Markdown(report Report) string {
	var b strings.Builder
	b.WriteString("## Visual diff\n\n")
	if len(report.Results) == 0 {
		b.WriteString("No visual targets matched the changed UI files.\n")
	} else if report.Failures == 0 {
		fmt.Fprintf(&b, "All %d target(s) matched the base screenshots.\n", len(report.Results))
	} else {
		fmt.Fprintf(&b, "%d of %d target(s) differ from base.\n", report.Failures, len(report.Results))
	}
	if len(report.ChangedUIFiles) > 0 {
		b.WriteString("\nChanged UI files: ")
		for i, f := range report.ChangedUIFiles {
			if i > 0 {
				b.WriteString(", ")
			}
			b.WriteString(githubx.EscapeInlineCode(f))
		}
		b.WriteString("\n")
	}
	if len(report.Results) > 0 {
		b.WriteString("\n| Target | Status | Diff pixels | Mismatch |\n| --- | --- | --- | --- |\n")
		for _, r := range report.Results {
			fmt.Fprintf(&b, "| %s | %s | %d | %.3f%% |\n",
				githubx.EscapeInlineCodeTableCell(r.ID),
				githubx.EscapeInlineCodeTableCell(r.Status),
				r.DiffPixels,
				r.MismatchRatio*100,
			)
		}
	}
	if report.Error != "" {
		b.WriteString("\n")
		b.WriteString(githubx.EscapeMarkdownText(report.Error))
		b.WriteString("\n")
	}
	return b.String()
}

func exceeds(diffPixels int, ratio float64, maxPixels int, maxRatio float64) bool {
	if maxPixels <= 0 && maxRatio <= 0 {
		return diffPixels > 0
	}
	if maxPixels > 0 && diffPixels > maxPixels {
		return true
	}
	if maxRatio > 0 && ratio > maxRatio {
		return true
	}
	return false
}

func resolveServers(opt Options) (string, string, []func(), error) {
	var closers []func()
	baseURL, headURL := opt.BaseURL, opt.HeadURL
	if headURL == "" && opt.HeadDir != "" {
		url, closeFn, err := serveStatic(abs(opt.Cwd, opt.HeadDir))
		if err != nil {
			return "", "", nil, err
		}
		closers = append(closers, closeFn)
		headURL = url
	}
	if baseURL == "" && opt.BaseDir != "" {
		url, closeFn, err := serveStatic(abs(opt.Cwd, opt.BaseDir))
		if err != nil {
			for _, c := range closers {
				c()
			}
			return "", "", nil, err
		}
		closers = append(closers, closeFn)
		baseURL = url
	}
	return baseURL, headURL, closers, nil
}

func serveStatic(dir string) (string, func(), error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", nil, err
	}
	srv := &http.Server{Handler: http.FileServer(http.Dir(dir)), ReadHeaderTimeout: 5 * time.Second}
	go srv.Serve(ln)
	url := "http://" + ln.Addr().String()
	return url, func() { _ = srv.Close(); _ = ln.Close() }, nil
}

func joinURL(base, urlPath string) (string, error) {
	if err := config.ValidateRelativeURLPath(urlPath); err != nil {
		return "", fmt.Errorf("invalid target URL path %q: %w", urlPath, err)
	}
	baseU, err := url.Parse(strings.TrimSpace(base))
	if err != nil {
		return "", fmt.Errorf("invalid base URL %q: %w", base, err)
	}
	baseScheme := strings.ToLower(baseU.Scheme)
	if (baseScheme != "http" && baseScheme != "https") || baseU.Host == "" {
		return "", fmt.Errorf("invalid base URL %q: must be http or https with a host", base)
	}
	relU, err := url.Parse(urlPath)
	if err != nil {
		return "", fmt.Errorf("invalid target URL path %q: %w", urlPath, err)
	}
	if relU.Scheme != "" || relU.Host != "" || relU.Opaque != "" || relU.User != nil {
		return "", fmt.Errorf("invalid target URL path %q: must be a relative URL path without a scheme or host", urlPath)
	}
	resolved := baseU.ResolveReference(relU)
	if !strings.EqualFold(resolved.Scheme, baseU.Scheme) || resolved.Host != baseU.Host {
		return "", fmt.Errorf("resolved URL %q escapes base origin %s://%s", resolved.String(), baseU.Scheme, baseU.Host)
	}
	return resolved.String(), nil
}

func pngDiffOptions(opt Options) pngdiff.Options {
	diffOpt := pngdiff.DefaultOptions()
	diffOpt.Threshold = opt.Threshold
	diffOpt.IncludeAA = opt.IncludeAA
	return diffOpt
}

func sanitize(id string) string {
	var b strings.Builder
	for _, r := range id {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '.' || r == '_' || r == '-' {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	prefix := b.String()
	if prefix == "" {
		prefix = "target"
	}
	sum := sha256.Sum256([]byte(id))
	return fmt.Sprintf("%s-%x", prefix, sum[:4])
}

func abs(cwd, p string) string {
	if filepath.IsAbs(p) {
		return p
	}
	return filepath.Join(cwd, p)
}

func firstExisting(cwd string, paths ...string) string {
	for _, p := range paths {
		if p == "" {
			continue
		}
		full := p
		if !filepath.IsAbs(full) {
			full = filepath.Join(cwd, p)
		}
		if _, err := os.Stat(full); err == nil {
			return full
		}
	}
	return ""
}

func indexCandidates(opt Options) []string {
	var out []string
	if opt.HeadDir != "" {
		out = append(out, FindStoryIndex(abs(opt.Cwd, opt.HeadDir))...)
	}
	out = append(out, "storybook-static/index.json", "storybook-static/stories.json")
	return out
}
