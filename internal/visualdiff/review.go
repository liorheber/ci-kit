package visualdiff

import (
	"github.com/liorheber/ci-kit/internal/pngdiff"
	"github.com/liorheber/ci-kit/internal/review"
)

// Keep provider evidence independent of the report schema. A target can be
// an arbitrary URL with a query string, so use a one-based result number.
type evidence struct {
	SizeChange    *pngdiff.SizeChange `json:"size_change,omitempty"`
	Target        int                 `json:"target_number"`
	DiffPixels    int                 `json:"diff_pixels"`
	MismatchRatio float64             `json:"mismatch_ratio"`
	Width         int                 `json:"width"`
	Height        int                 `json:"height"`
	IgnoredAA     int                 `json:"ignored_aa_pixels"`
	RegionCount   int                 `json:"region_count"`
	Regions       []pngdiff.Region    `json:"regions"`
}

func (r Report) evidence() []evidence {
	var changes []evidence
	for i, t := range r.Results {
		if t.Status != "fail" || len(t.Regions) == 0 {
			continue
		}
		changes = append(changes, evidence{
			SizeChange: t.SizeChange, Target: i + 1, DiffPixels: t.DiffPixels, MismatchRatio: t.MismatchRatio, Width: t.Width, Height: t.Height,
			IgnoredAA: t.IgnoredAAPixels, RegionCount: t.RegionCount, Regions: t.Regions[:min(3, len(t.Regions))],
		})
		if len(changes) == 8 {
			break
		}
	}
	return changes
}

func (r *Report) analyze(opt review.Options) {
	if !opt.AI {
		return
	}
	if changes := r.evidence(); len(changes) > 0 {
		r.Analysis = review.Analyze(opt, "visual-diff", changes)
	}
}
