package prbrief

import (
	"fmt"
	"path"
	"strings"

	"github.com/liorheber/ci-kit/internal/changefacts"
	"github.com/liorheber/ci-kit/internal/githubx"
	"github.com/liorheber/ci-kit/internal/gitx"
	"github.com/liorheber/ci-kit/internal/rich"
)

func mapPath(name string) string {
	if dir := path.Dir(name); dir != "." && len(dir)+len(name) < 84 {
		return path.Join(path.Base(dir), path.Base(name))
	}
	return name
}

func (b Brief) highlights() []changefacts.Fact {
	return changefacts.Select(b.Changes, 5)
}

// Prefer a direct module edge and a consumer outside the patch. Package
// imports are weaker evidence and never imply a call to a specific symbol.
func (b Brief) consumer() (ReviewItem, Reference, bool) {
	var file ReviewItem
	var ref Reference
	best := -1
	for _, item := range b.ReviewPlan {
		for _, r := range item.Callers {
			score := 0
			if r.Symbol != "" {
				score += 12
				if item.TestCommand != "" {
					score += 6
				}
				if item.Status == gitx.StatusAdded {
					score += 3
				}
			}
			if item.priority >= 6 {
				score += 3
			}
			if r.Kind != "package" {
				score += 4
			}
			if r.Status == "unchanged" {
				score += 2
			}
			if item.TestStatus == "unchanged" || item.TestStatus == "no_match" {
				score++
			}
			if score > best {
				best, file, ref = score, item, r
			}
		}
	}
	return file, ref, best >= 0
}

func changeLabel(f changefacts.Fact) string {
	return map[string]string{"added": "Added", "changed": "Changed", "removed": "Removed"}[f.Change]
}

func (r Report) View() rich.View {
	b := r.Brief
	n := b.BlastRadius
	v := rich.View{Name: "pr-brief", Title: "PR brief", Status: "Review changes", Metrics: [3]string{
		fmt.Sprintf("%d added · %d modified", n.Added, n.Modified), fmt.Sprintf("%d potential importers", n.ImporterCount), fmt.Sprintf("%d without test edits", b.TestGaps)}}
	if n.Deleted+n.Renamed > 0 {
		v.Metrics[1] = fmt.Sprintf("%d removed · %d renamed", n.Deleted, n.Renamed)
	}
	if n.FileCount == 0 {
		v.Status = "No changes"
		return v
	}
	if len(b.ReviewPlan) == 0 {
		v.Status = "Tests or stories only"
		return v
	}
	if b.ScanLimited || b.ChangesLimited {
		v.Status = "Partial scan"
		v.Tone = rich.Caution
	}
	add := func(label, title, detail string, tone rich.Tone) {
		v.Highlights = append(v.Highlights, rich.Highlight{Label: label, Title: title, Detail: detail, Tone: tone})
	}
	focus := b.ReviewPlan[0]
	risk := focus.priority >= 6 || focus.TestStatus == "removed"
	if risk {
		title := commentReason(focus) + " · " + mapPath(focus.Path)
		check := focus.Check
		for _, f := range b.Changes {
			if f.Kind == "permission" && f.Path == focus.Path {
				title = f.Summary() + " · " + path.Base(f.Path)
				check = f.Check
				break
			}
		}
		tone := rich.Caution
		if focus.priority >= 10 {
			tone = rich.Danger
		}
		add("Risk", title, check, tone)
	}
	for _, f := range b.highlights() {
		if f.Kind == "permission" && risk && f.Path == focus.Path {
			continue
		}
		detail := f.Purpose
		if detail == "" {
			detail = mapPath(f.Path) + " · " + f.Check
		}
		tone := rich.Info
		if f.Change == "removed" {
			tone = rich.Caution
		}
		add(changeLabel(f), f.Summary(), detail, tone)
		if len(v.Highlights) >= 3 {
			break
		}
	}
	if len(b.Dependencies) > 0 {
		d := b.Dependencies[0]
		add("Dependency", changeLabel(d)+" "+d.Summary(), d.Check, rich.Info)
	}
	if file, ref, ok := b.consumer(); ok {
		source := mapPath(file.Path)
		if ref.Kind == "package" {
			source = path.Dir(file.Path) + " package"
		}
		detail := file.Check
		if file.Command != "" {
			detail = file.Command
		}
		if file.TestCommand != "" {
			detail = file.TestCommand
		}
		title := mapPath(ref.Path) + " imports " + source
		if ref.Symbol != "" {
			title = mapPath(ref.Path) + " references " + ref.Symbol + " in " + mapPath(file.Path)
		}
		add("Consumer", title, detail, rich.Info)
	}
	if len(v.Highlights) == 0 {
		add("Review", mapPath(focus.Path)+" · "+string(focus.Status), focus.Check, rich.Info)
	}
	return v
}

// Keep each observation linked even when a client cannot display the SVG.
func (b Brief) digest(md bool) string {
	var out strings.Builder
	code := clean
	text := clean
	if md {
		code = func(s string) string { return githubx.EscapeInlineCode(clean(s)) }
		text = func(s string) string { return githubx.EscapeMarkdownInline(clean(s)) }
	}
	loc := locationLabel(md, code)
	line := func(label, value string) {
		if md {
			fmt.Fprintf(&out, "- **%s** · %s\n", label, value)
		} else {
			fmt.Fprintf(&out, "  %s · %s\n", label, value)
		}
	}
	fact := func(f changefacts.Fact) {
		link := loc(mapPath(f.Path), f.Line, f.URL)
		detail := f.Purpose
		if f.Change == "removed" || f.Change == "changed" && f.Before != "" {
			detail = f.Check
		}
		if detail != "" {
			detail = " · " + text(detail)
		}
		line(changeLabel(f), code(f.Summary())+detail+" · "+link)
	}
	for _, f := range b.highlights() {
		if f.Kind == "permission" {
			line("Permission", code(f.Summary())+" · "+text(f.Check))
			continue
		}
		fact(f)
	}
	for _, item := range b.ReviewPlan {
		if item.Status == gitx.StatusModified && len(item.Functions) > 0 && item.surface == "" && item.method == "" {
			line("Changed", code(strings.Join(item.Functions[:min(3, len(item.Functions))], ", "))+" in "+loc(mapPath(item.Path), item.Line, item.URL))
			break
		}
	}
	if len(b.Changes) == 0 && len(b.ReviewPlan) > 0 {
		seen := map[gitx.FileStatus]bool{}
		for _, f := range b.ReviewPlan {
			if len(f.Functions) > 0 || b.ReviewPlan[0].priority >= 6 || seen[f.Status] || f.priority >= 6 || f.method != "" || f.prOutput {
				continue
			}
			seen[f.Status] = true
			label := map[gitx.FileStatus]string{gitx.StatusAdded: "Added", gitx.StatusModified: "Changed", gitx.StatusRenamed: "Renamed", gitx.StatusDeleted: "Removed"}[f.Status]
			if label != "" {
				line(label, loc(mapPath(f.Path), f.Line, f.URL)+" · "+text(f.Reason))
			}
		}
	}
	for _, d := range b.Dependencies[:min(3, len(b.Dependencies))] {
		line("Dependency", changeLabel(d)+" "+code(d.Summary())+" · "+loc(mapPath(d.Path), d.Line, d.URL))
	}
	if file, ref, ok := b.consumer(); ok {
		source := mapPath(file.Path)
		if ref.Kind == "package" {
			source = path.Dir(file.Path) + " package"
		}
		relation := " imports " + code(source)
		if ref.Symbol != "" {
			relation = " references " + code(ref.Symbol) + " in " + code(file.Path)
		}
		if file.TestCommand != "" {
			relation += " · " + code(file.TestCommand)
		} else if file.Command != "" {
			relation += " · " + code(file.Command)
		}
		line("Consumer", loc(mapPath(ref.Path), ref.Line, ref.URL)+relation)
	}
	if b.ChangesLimited {
		line("Partial", "Some declarations or manifests were omitted. Check the full diff.")
	}
	return out.String()
}
