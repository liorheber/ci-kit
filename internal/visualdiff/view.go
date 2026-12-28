package visualdiff

import (
	"fmt"
	"image"
	"sync"

	"github.com/liorheber/ci-kit/internal/rich"
)

// Captures run concurrently. Keep just the largest failing crop, with a
// stable tie-breaker. Never open a PR-supplied path to construct an upload.
type preview struct {
	sync.Mutex
	pixels int
	id     string
	focus  [3]image.Image
}

func (p *preview) consider(r TargetResult, img [3]image.Image) {
	if p == nil || img[0] == nil || r.Status != "fail" {
		return
	}
	p.Lock()
	defer p.Unlock()
	if r.DiffPixels > p.pixels || r.DiffPixels == p.pixels && r.ID < p.id {
		p.id, p.pixels, p.focus = r.ID, r.DiffPixels, img
	}
}

func (r Report) View() rich.View { return r.view(nil) }

func (r Report) view(p *preview) rich.View {
	v := rich.View{Name: "visual-diff", Title: "Visual diff", Status: r.headline(),
		Metrics: [3]string{fmt.Sprintf("%d selected", len(r.Selected)), fmt.Sprintf("%d omitted", r.OmittedTargets), fmt.Sprintf("%d UI files", len(r.ChangedUIFiles))},
		Columns: [3]string{"Target", "Difference", "Largest region"}}
	if len(r.Results) == 0 {
		if r.Error != "" {
			v.Tone = rich.Danger
		}
		return v
	}
	v.Tone = rich.Good
	if r.OmittedTargets > 0 {
		v.Tone = rich.Caution
	}
	if r.Failures > 0 {
		v.Tone = rich.Danger
	}
	var changed, newCount int
	top := -1
	for i, t := range r.Results {
		if t.Status == "new" {
			newCount++
		}
		if t.DiffPixels > 0 {
			changed++
		}
		if t.Status == "fail" && (top < 0 || t.DiffPixels > r.Results[top].DiffPixels || t.DiffPixels == r.Results[top].DiffPixels && t.ID < r.Results[top].ID) {
			top = i
		}
	}
	v.Metrics = [3]string{fmt.Sprintf("%d captured", len(r.Results)-r.Errors), fmt.Sprintf("%d changed", changed), fmt.Sprintf("%d new", newCount)}
	if top >= 0 {
		t := r.Results[top]
		region := rich.Cell{Label: "See full diff"}
		if len(t.Regions) > 0 {
			z := t.Regions[0]
			region = rich.Cell{Label: z.Position, Detail: fmt.Sprintf("%d x %d at (%d, %d)", z.Width, z.Height, z.X, z.Y), Tone: rich.Caution}
			if z.Shift != nil {
				region.Detail = fmt.Sprintf("Shift x %+d, y %+d px", z.Shift.DX, z.Shift.DY)
			}
		}
		v.Rows = []rich.Row{{
			{Label: fmt.Sprintf("Target %d", top+1), Detail: "Largest failing diff"},
			{Label: fmt.Sprintf("%d px", t.DiffPixels), Detail: fmt.Sprintf("%.3f%% mismatch", t.MismatchRatio*100), Tone: rich.Danger},
			region,
		}}
		if p != nil && p.id == t.ID {
			v.Focus = p.focus
		}
	}
	return v
}
