package visualdiff

import (
	"fmt"
	"io"
	"math"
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
	"github.com/liorheber/ci-kit/internal/review"
)

var (
	findChromeFunc = chrome.Find
	captureFunc    = chrome.Capture
)

type Options struct {
	Review          review.Options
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
	pngdiff.Spatial
	FocusPNG      string  `json:"focus_png,omitempty"`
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
	Analysis       *review.Analysis `json:"analysis,omitempty"`
	MaxDiffPixels  int              `json:"max_diff_pixels"`
	MaxDiffRatio   float64          `json:"max_diff_ratio"`
	Threshold      float64          `json:"threshold"`
	IncludeAA      bool             `json:"include_aa"`
	OmittedTargets int              `json:"omitted_targets,omitempty"`
	OK             bool             `json:"ok"`
	Command        string           `json:"command"`
	Base           string           `json:"base"`
	Head           string           `json:"head"`
	ChangedFiles   []string         `json:"changed_files"`
	ChangedUIFiles []string         `json:"changed_ui_files"`
	Selected       []StoryTarget    `json:"selected"`
	Results        []TargetResult   `json:"results"`
	Failures       int              `json:"failures"`
	Errors         int              `json:"errors,omitempty"`
	OutputDir      string           `json:"output_dir"`
	Comment        string           `json:"comment,omitempty"`
	Error          string           `json:"error,omitempty"`
}

func Run(opt Options) (Report, error) {
	if err := opt.Review.Validate(); err != nil {
		return Report{}, err
	}
	if opt.MaxStories < 0 || opt.MaxDiffPixels < 0 {
		return Report{}, fmt.Errorf("max-stories and max-diff-pixels must be nonnegative")
	}
	if math.IsNaN(opt.MaxDiffRatio) || opt.MaxDiffRatio < 0 || opt.MaxDiffRatio > 1 || math.IsNaN(opt.Threshold) || opt.Threshold < 0 || opt.Threshold > 1 {
		return Report{}, fmt.Errorf("threshold and max-diff-ratio must be between 0 and 1")
	}
	if (opt.BasePNG == "") != (opt.HeadPNG == "") {
		return Report{}, fmt.Errorf("provide both --base-png and --head-png")
	}
	if opt.Cwd == "" {
		opt.Cwd = "."
	}
	if opt.Base == "" {
		opt.Base = "origin/main"
	}
	if opt.Head == "" {
		opt.Head = "HEAD"
	}
	if opt.Threshold == 0 {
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
		Threshold:      opt.Threshold,
		MaxDiffPixels:  opt.MaxDiffPixels,
		MaxDiffRatio:   opt.MaxDiffRatio,
		IncludeAA:      opt.IncludeAA,
		Command:        "visual-diff",
		OutputDir:      opt.OutputDir,
		ChangedFiles:   []string{},
		ChangedUIFiles: []string{},
		Selected:       []StoryTarget{},
		Results:        []TargetResult{},
	}

	// Direct PNG compare path: no git or Chrome required.
	if opt.BasePNG != "" && opt.HeadPNG != "" {
		report.Selected = []StoryTarget{{ID: "png-pair", Title: "png-pair", Name: "png-pair"}}
		if opt.DryRun {
			report.OK = true
			return report, nil
		}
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
		report.OmittedTargets = len(targets) - opt.MaxStories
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

	baseURL, headURL, baseSrv, headSrv, closers, err := resolveServers(opt)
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

	var baseStoryIDs map[string]struct{}
	if len(targets) > 0 {
		baseStoryIDs, err = loadBaseStoryIDs(opt, baseURL)
		if err != nil {
			return report, fmt.Errorf("base storybook index: %w", err)
		}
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
		names := artifactNames(targets)
		for i, target := range targets {
			wg.Add(1)
			go func(idx int, target StoryTarget) {
				defer wg.Done()
				results[idx] = captureAndDiffTarget(target, opt, names[idx], chromeBin, baseURL, headURL, baseSrv, headSrv, baseStoryIDs, sem)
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
		if r.Status != "pass" && r.Status != "new" {
			failures++
		}
	}
	report.Failures = failures
	report.Errors = errors
	report.OK = failures == 0 && errors == 0
	report.analyze(opt.Review)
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

func captureAndDiffTarget(target StoryTarget, opt Options, safe, chromeBin, baseURL, headURL string, baseSrv, headSrv *staticServer, baseStoryIDs map[string]struct{}, sem chan struct{}) TargetResult {
	baseShot := filepath.Join(opt.OutputDir, safe+".base.png")
	headShot := filepath.Join(opt.OutputDir, safe+".head.png")
	diffShot := filepath.Join(opt.OutputDir, safe+".diff.png")
	result := TargetResult{ID: target.ID, Title: target.Title, BasePNG: baseShot, HeadPNG: headShot, DiffPNG: diffShot}
	// An error or newly added story must never reuse an earlier comparison.
	_ = os.Remove(filepath.Join(opt.OutputDir, safe+".focus.png"))
	_ = os.Remove(diffShot)

	headTargetURL, err := joinURL(headURL, target.URLPath)
	if err != nil {
		result.Status = "error"
		result.Message = err.Error()
		return result
	}

	if baseStoryIDs != nil && isStoryTarget(target) {
		if _, existsInBase := baseStoryIDs[target.ID]; !existsInBase {
			_ = os.Remove(baseShot)
			result.BasePNG = ""
			result.DiffPNG = ""
			if err := probeTargetURL(headTargetURL, headSrv != nil); err != nil {
				result.Status = "error"
				result.Message = err.Error()
				return result
			}
			sem <- struct{}{}
			headErr := captureFunc(chrome.CaptureOptions{
				ChromePath:   opt.ChromePath,
				ResolvedPath: chromeBin,
				URL:          headTargetURL,
				OutPath:      headShot,
				Width:        opt.ViewportWidth,
				Height:       opt.ViewportHeight,
				WaitMS:       opt.WaitMS,
			})
			<-sem
			if headErr != nil {
				result.Status = "error"
				result.Message = headErr.Error()
				return result
			}
			if headSrv != nil {
				if code := headSrv.statusFor(headTargetURL); code >= 400 {
					result.Status = "error"
					result.Message = fmt.Sprintf("HTTP %d %s for %s", code, http.StatusText(code), headTargetURL)
					return result
				}
			}
			result.Status = "new"
			result.Message = fmt.Sprintf("story %q is not present in base Storybook index", target.ID)
			return result
		}
	}

	baseTargetURL, err := joinURL(baseURL, target.URLPath)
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
		if err := probeTargetURL(baseTargetURL, baseSrv != nil); err != nil {
			baseErr = err
			return
		}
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
		if baseErr == nil && baseSrv != nil {
			if code := baseSrv.statusFor(baseTargetURL); code >= 400 {
				baseErr = fmt.Errorf("HTTP %d %s for %s", code, http.StatusText(code), baseTargetURL)
			}
		}
	}()

	go func() {
		defer captureWG.Done()
		if err := probeTargetURL(headTargetURL, headSrv != nil); err != nil {
			headErr = err
			return
		}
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
		if headErr == nil && headSrv != nil {
			if code := headSrv.statusFor(headTargetURL); code >= 400 {
				headErr = fmt.Errorf("HTTP %d %s for %s", code, http.StatusText(code), headTargetURL)
			}
		}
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

	// Limit concurrent image buffers as well as browser processes.
	sem <- struct{}{}
	defer func() { <-sem }()
	if err := result.compare(opt); err != nil {
		result.Status = "error"
		result.Message = err.Error()
	}
	return result
}

func (r *TargetResult) compare(opt Options) error {
	focus := strings.TrimSuffix(r.DiffPNG, ".diff.png") + ".focus.png"
	diff, err := pngdiff.DiffFiles(r.BasePNG, r.HeadPNG, r.DiffPNG, pngdiff.Options{
		Threshold: opt.Threshold, IncludeAA: opt.IncludeAA, Spatial: &r.Spatial, FocusPath: focus,
	})
	if err != nil {
		return err
	}
	r.DiffPixels = diff.DiffPixels
	r.TotalPixels = diff.TotalPixels
	r.MismatchRatio = diff.MismatchRatio
	if diff.DiffPixels > 0 {
		r.FocusPNG = focus
	} else if err := os.Remove(focus); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("clear previous focus PNG: %w", err)
	}
	r.Status = "pass"
	if exceeds(diff.DiffPixels, diff.MismatchRatio, opt.MaxDiffPixels, opt.MaxDiffRatio) {
		r.Status = "fail"
	}
	return nil
}

func runPNGPair(opt Options, report Report) (Report, error) {
	if err := os.MkdirAll(opt.OutputDir, 0o755); err != nil {
		return report, err
	}
	pair := TargetResult{ID: "png-pair", Title: "png-pair", BasePNG: abs(opt.Cwd, opt.BasePNG), HeadPNG: abs(opt.Cwd, opt.HeadPNG), DiffPNG: filepath.Join(opt.OutputDir, "pair.diff.png")}
	for _, file := range []string{pair.BasePNG, pair.HeadPNG} {
		input, err := os.Stat(file)
		if err != nil {
			continue
		}
		for _, name := range []string{"pair.diff.png", "pair.focus.png"} {
			if output, err := os.Stat(filepath.Join(opt.OutputDir, name)); err == nil && os.SameFile(input, output) {
				return report, fmt.Errorf("input PNG would be overwritten by %s, choose a different --output-dir", name)
			}
		}
	}
	if err := pair.compare(opt); err != nil {
		return report, err
	}
	report.Results = []TargetResult{pair}
	if pair.Status != "pass" {
		report.Failures = 1
	}
	report.OK = pair.Status == "pass"
	report.analyze(opt.Review)
	return report, nil
}

// URLs and story IDs can collide once sanitized or on case-insensitive
// filesystems. Assign distinct output names before launching any goroutines.
func artifactNames(targets []StoryTarget) []string {
	names := make([]string, len(targets))
	seen := map[string]bool{}
	for i, t := range targets {
		base := sanitize(t.ID)
		if len(base) > 160 {
			base = base[:160]
		}
		name := base
		for j := 2; seen[strings.ToLower(name)]; j++ {
			name = fmt.Sprintf("%s-%d", base, j)
		}
		seen[strings.ToLower(name)] = true
		names[i] = name
	}
	return names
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

type staticServer struct {
	url     string
	closeFn func()
	mu      sync.Mutex
	status  map[string]int
}

func (s *staticServer) record(urlPath string, code int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.status == nil {
		s.status = map[string]int{}
	}
	s.status[urlPath] = code
}

func (s *staticServer) statusFor(rawURL string) int {
	u, err := url.Parse(rawURL)
	if err != nil {
		return 0
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.status[u.Path]
}

type statusResponseWriter struct {
	http.ResponseWriter
	code        int
	wroteHeader bool
}

func (w *statusResponseWriter) WriteHeader(code int) {
	if !w.wroteHeader {
		w.code = code
		w.wroteHeader = true
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *statusResponseWriter) Write(b []byte) (int, error) {
	if !w.wroteHeader {
		w.code = http.StatusOK
		w.wroteHeader = true
	}
	return w.ResponseWriter.Write(b)
}

func resolveServers(opt Options) (string, string, *staticServer, *staticServer, []func(), error) {
	var closers []func()
	var baseSrv, headSrv *staticServer
	baseURL, headURL := opt.BaseURL, opt.HeadURL
	if headURL == "" && opt.HeadDir != "" {
		srv, err := serveStatic(abs(opt.Cwd, opt.HeadDir))
		if err != nil {
			return "", "", nil, nil, nil, err
		}
		closers = append(closers, srv.closeFn)
		headSrv = srv
		headURL = srv.url
	}
	if baseURL == "" && opt.BaseDir != "" {
		srv, err := serveStatic(abs(opt.Cwd, opt.BaseDir))
		if err != nil {
			for _, c := range closers {
				c()
			}
			return "", "", nil, nil, nil, err
		}
		closers = append(closers, srv.closeFn)
		baseSrv = srv
		baseURL = srv.url
	}
	return baseURL, headURL, baseSrv, headSrv, closers, nil
}

func serveStatic(dir string) (*staticServer, error) {
	info, err := os.Stat(dir)
	if err != nil {
		return nil, fmt.Errorf("static directory %q: %w", dir, err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("static directory %q is not a directory", dir)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	ss := &staticServer{
		url:    "http://" + ln.Addr().String(),
		status: map[string]int{},
	}
	fs := http.FileServer(http.Dir(dir))
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rec := &statusResponseWriter{ResponseWriter: w, code: http.StatusOK}
		fs.ServeHTTP(rec, r)
		ss.record(r.URL.Path, rec.code)
	})
	srv := &http.Server{Handler: handler, ReadHeaderTimeout: 5 * time.Second}
	go srv.Serve(ln)
	ss.closeFn = func() { _ = srv.Close(); _ = ln.Close() }
	return ss, nil
}

func isStoryTarget(target StoryTarget) bool {
	return !strings.HasPrefix(target.ID, "url:") && target.ID != "fallback"
}

func loadBaseStoryIDs(opt Options, baseURL string) (map[string]struct{}, error) {
	if opt.BaseDir != "" {
		baseIndexPath := firstExisting(opt.Cwd, FindStoryIndex(abs(opt.Cwd, opt.BaseDir))...)
		if baseIndexPath == "" {
			return nil, nil
		}
		stories, err := LoadStorybookIndex(baseIndexPath)
		if err != nil {
			return nil, err
		}
		ids := make(map[string]struct{}, len(stories))
		for _, s := range stories {
			ids[s.ID] = struct{}{}
		}
		return ids, nil
	}
	if baseURL == "" {
		return nil, nil
	}
	client := &http.Client{Timeout: 2 * time.Second}
	for _, name := range []string{"/index.json", "/stories.json"} {
		idxURL, err := joinURL(baseURL, name)
		if err != nil {
			continue
		}
		resp, err := client.Get(idxURL)
		if err != nil {
			return nil, nil
		}
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, 10<<20))
		_ = resp.Body.Close()
		if readErr != nil || resp.StatusCode != http.StatusOK {
			continue
		}
		stories, parseErr := ParseStorybookIndex(body)
		if parseErr != nil {
			continue
		}
		ids := make(map[string]struct{}, len(stories))
		for _, s := range stories {
			ids[s.ID] = struct{}{}
		}
		return ids, nil
	}
	return nil, nil
}

func probeTargetURL(rawURL string, requireReachable bool) error {
	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Head(rawURL)
	if err != nil {
		if requireReachable {
			return fmt.Errorf("probe %s: %w", rawURL, err)
		}
		return nil
	}
	_ = resp.Body.Close()
	if resp.StatusCode == http.StatusMethodNotAllowed {
		resp, err = client.Get(rawURL)
		if err != nil {
			if requireReachable {
				return fmt.Errorf("probe %s: %w", rawURL, err)
			}
			return nil
		}
		_ = resp.Body.Close()
	}
	if resp.StatusCode >= 400 {
		return fmt.Errorf("HTTP %d %s for %s", resp.StatusCode, http.StatusText(resp.StatusCode), rawURL)
	}
	return nil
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

func sanitize(id string) string {
	var b strings.Builder
	for _, r := range id {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '.' || r == '_' || r == '-' {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	if b.Len() == 0 {
		return "target"
	}
	return b.String()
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
