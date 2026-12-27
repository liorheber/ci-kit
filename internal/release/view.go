package release

import (
	"fmt"
	"strings"

	"github.com/liorheber/ci-kit/internal/rich"
)

func (r Report) View() rich.View {
	q := r.Quality
	v := rich.View{Name: "release", Title: "Release preview", Status: r.previewStatus(), Tone: rich.Good,
		Metrics: [3]string{fmt.Sprintf("%d of %d included", q.Included, len(r.Changes)), count(len(r.Entries), "note"), fmt.Sprintf("%d breaking", q.Breaking)},
		Columns: [3]string{"From", "Target", "Audience"}, Flow: true}
	if len(q.Blockers) > 0 {
		v.Tone = rich.Danger
	} else if !q.Ready {
		v.Tone = rich.Caution
	}
	from, _, _ := strings.Cut(r.bounds(), "..")
	if from == "" {
		from = "Start of history"
	}
	to := r.Tag
	if to == "" {
		to = short(r.Scope.Head)
	}
	detail := count(len(q.Blockers), "blocker")
	if len(q.Blockers) > 0 {
		detail = q.Blockers[0].Reason
	} else if len(r.Entries) > 0 {
		detail = r.Entries[0].Section
		if len(r.Entries) > 1 {
			detail += fmt.Sprintf(" +%d more", len(r.Entries)-1)
		}
	} else {
		detail = "Check exclusions"
	}
	v.Rows = append(v.Rows, rich.Row{
		{Label: from, Detail: "Base revision"},
		{Label: to, Detail: count(q.WithEvidence, "change") + " with evidence"},
		{Label: r.Audience, Detail: detail, Tone: v.Tone},
	})
	return v
}
