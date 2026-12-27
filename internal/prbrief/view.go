package prbrief

import (
	"fmt"
	"path"

	"github.com/liorheber/ci-kit/internal/rich"
)

func mapPath(name string) string {
	if dir := path.Dir(name); dir != "." && len(path.Base(dir))+len(path.Base(name)) < 25 {
		return path.Join(path.Base(dir), path.Base(name))
	}
	return path.Base(name)
}

func (r Report) View() rich.View {
	b := r.Brief
	n := b.BlastRadius.FileCount
	v := rich.View{Name: "pr-brief", Title: "PR brief", Status: "Review map", Flow: true,
		Metrics: [3]string{fmt.Sprintf("%d %s changed", n, plural(n, "file")), fmt.Sprintf("%d potential %s", b.BlastRadius.ImporterCount, plural(b.BlastRadius.ImporterCount, "importer")), fmt.Sprintf("%d without test edits", b.TestGaps)},
		Columns: [3]string{"Importer", "Changed file", "Related test"}}
	if n == 0 {
		v.Status = "No changes"
	} else if len(b.ReviewPlan) == 0 {
		v.Status = "Tests or stories only"
	}
	if b.ScanLimited {
		v.Status = "Partial scan"
		v.Tone = rich.Caution
	}
	lead := -1
	if a := r.Analysis; a != nil && a.Advice != nil && a.Advice.Target > 0 && a.Advice.Target <= len(b.ReviewPlan) {
		lead = a.Advice.Target - 1
	}
	for _, idx := range summaryTargets(b.ReviewPlan, lead) {
		item := b.ReviewPlan[idx]
		row := rich.Row{
			{Label: "None found", Detail: "In scanned files"},
			{Label: mapPath(item.Path), Detail: fmt.Sprintf("%s +%d / -%d", item.Status, item.Added, item.Removed)},
			{Label: "Not assessed", Detail: item.Reason},
		}
		if item.priority >= 10 {
			row[1].Tone = rich.Danger
		}
		if len(item.Callers) > 0 {
			c := item.Callers[0]
			kind := "Module import"
			if c.Kind == "package" {
				kind = "Package import"
			}
			if len(item.Callers) > 1 {
				kind += fmt.Sprintf(" +%d more", len(item.Callers)-1)
			}
			row[0] = rich.Cell{Label: mapPath(c.Path), Detail: kind}
		}
		switch item.TestStatus {
		case "unknown":
			row[2] = rich.Cell{Label: "Partial scan", Detail: "Verify manually", Tone: rich.Caution}
		case "no_match":
			row[2] = rich.Cell{Label: "No match found", Detail: "Check shared tests", Tone: rich.Caution}
		case "removed", "unchanged", "changed":
			for _, test := range item.Tests {
				if test.testStatus() == item.TestStatus {
					row[2] = rich.Cell{Label: path.Base(test.Path), Detail: item.TestStatus, Tone: map[string]rich.Tone{"changed": rich.Good, "removed": rich.Danger, "unchanged": rich.Caution}[item.TestStatus]}
					break
				}
			}
		}
		v.Rows = append(v.Rows, row)
	}
	return v
}
