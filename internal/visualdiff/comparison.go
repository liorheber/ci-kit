package visualdiff

import (
	"fmt"
	"image"
	"os"
	"path/filepath"
	"strings"

	"github.com/liorheber/ci-kit/internal/pngdiff"
)

func (r *TargetResult) compare(opt Options) error {
	focus := strings.TrimSuffix(r.DiffPNG, ".diff.png") + ".focus.png"
	var panels [3]image.Image
	diff, err := pngdiff.DiffFiles(r.BasePNG, r.HeadPNG, r.DiffPNG, pngdiff.Options{
		Threshold: opt.Threshold, ThresholdSet: true, IncludeAA: opt.IncludeAA, Spatial: &r.Spatial, FocusPath: focus, Focus: &panels,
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
	opt.preview.consider(*r, panels)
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
