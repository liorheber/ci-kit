package visualdiff

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode"

	"github.com/liorheber/ci-kit/internal/githubx"
	"github.com/liorheber/ci-kit/internal/pngdiff"
	"github.com/liorheber/ci-kit/internal/term"
)

func (r Report) limits() string {
	var limits []string
	if r.MaxDiffPixels > 0 || r.MaxDiffRatio == 0 {
		limits = append(limits, fmt.Sprintf("%d px", r.MaxDiffPixels))
	}
	if r.MaxDiffRatio > 0 {
		limits = append(limits, fmt.Sprintf("%g%%", r.MaxDiffRatio*100))
	}
	return "Allowed per target · " + strings.Join(limits, " and ")
}

func (r Report) headline() string {
	if r.Error != "" {
		return "No matching targets"
	}
	if len(r.Results) == 0 {
		if len(r.Selected) > 0 {
			return fmt.Sprintf("%d selected · no screenshots taken", len(r.Selected))
		}
		return "No targets selected"
	}
	var parts []string
	if r.Errors == 1 {
		parts = append(parts, "1 capture or comparison error")
	} else if r.Errors > 1 {
		parts = append(parts, fmt.Sprintf("%d capture or comparison errors", r.Errors))
	}
	if failures := r.Failures - r.Errors; failures > 0 {
		parts = append(parts, fmt.Sprintf("%d of %d over limit", failures, len(r.Results)))
	}
	newCount := 0
	for _, t := range r.Results {
		if t.Status == "new" {
			newCount++
		}
	}
	if r.Failures == 0 && len(r.Results) > newCount {
		parts = append(parts, fmt.Sprintf("%d within limits", len(r.Results)-newCount))
	}
	if newCount > 0 {
		parts = append(parts, fmt.Sprintf("%d new without a baseline", newCount))
	}
	return strings.Join(parts, " · ")
}

func describe(region pngdiff.Region, total int) string {
	details := fmt.Sprintf("%s · %d×%d at (%d, %d) · %d px",
		region.Position, region.Width, region.Height, region.X, region.Y, region.DiffPixels)
	share := fmt.Sprintf("%.1f%% of changes", 100*float64(region.DiffPixels)/float64(total))
	if d := region.Shift; d != nil {
		var moves []string
		if d.DX != 0 {
			moves = append(moves, direction(d.DX, "right", "left"))
		}
		if d.DY != 0 {
			moves = append(moves, direction(d.DY, "down", "up"))
		}
		return "Shifted " + strings.Join(moves, ", ") + " · " + share + " · " + details
	}
	return details + " (" + share + ")"
}

func direction(n int, positive, negative string) string {
	if n < 0 {
		return fmt.Sprintf("%d px %s", -n, negative)
	}
	return fmt.Sprintf("%d px %s", n, positive)
}

func resizeNote(s *pngdiff.SizeChange) string {
	return fmt.Sprintf("Base %d×%d, head %d×%d. Verify viewport sizes first.", s.BaseWidth, s.BaseHeight, s.HeadWidth, s.HeadHeight)
}

func (r Report) coverage() string {
	if r.OmittedTargets > 0 {
		return fmt.Sprintf("%d more matched. Use --max-stories %d to include all.", r.OmittedTargets, len(r.Selected)+r.OmittedTargets)
	}
	if len(r.Selected) == 0 && len(r.Results) == 0 && len(r.ChangedUIFiles) > 0 {
		return "Check --storybook-index or map the changed files in .ci-kit.yml."
	}
	return ""
}

// Human renders measurements alongside the artifact that verifies them.
func Human(r Report) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s · %s\n", term.Bold("Visual diff"), r.headline())
	if r.Error != "" {
		fmt.Fprintln(&b, term.Red(singleLine(r.Error)))
	}
	if s := r.coverage(); s != "" {
		fmt.Fprintln(&b, term.Yellow(s))
	}
	if len(r.Results) == 0 {
		for _, s := range r.Selected {
			fmt.Fprintf(&b, "  %s\n", singleLine(s.ID))
		}
		if r.Comment != "" {
			fmt.Fprintf(&b, "\nPR comment · %s\n", singleLine(r.Comment))
		}
		return b.String()
	}
	fmt.Fprintln(&b, r.limits())
	if r.Failures > r.Errors {
		fmt.Fprintln(&b, "Compare base, head and diff from left to right in each focus PNG.")
	}
	for i, t := range r.Results {
		id := singleLine(t.ID)
		switch t.Status {
		case "error":
			fmt.Fprintf(&b, "\n%s · #%d %s\n  %s\n", term.Red("Error"), i+1, id, singleLine(t.Message))
		case "new":
			fmt.Fprintf(&b, "\n%s · #%d %s\n  Review the first capture in %s\n", term.Yellow("New"), i+1, id, singleLine(t.HeadPNG))
		default:
			status := term.Green("Pass")
			if t.Status == "fail" {
				status = term.Red("Fail")
			}
			fmt.Fprintf(&b, "\n%s · #%d %s · %d px (%.3f%%)\n", status, i+1, id, t.DiffPixels, 100*t.MismatchRatio)
			if t.SizeChange != nil {
				fmt.Fprintf(&b, "  %s\n", resizeNote(t.SizeChange))
			}
			for _, region := range t.Regions[:min(3, len(t.Regions))] {
				line := describe(region, t.DiffPixels)
				if region.Shift != nil {
					line = strings.Replace(line, " of changes · ", " of changes\n    ", 1)
				}
				fmt.Fprintf(&b, "  %s\n", line)
			}
			if t.RegionCount > 3 {
				fmt.Fprintf(&b, "  %d more regions in the full diff\n", t.RegionCount-3)
			}
			if t.IgnoredAAPixels > 0 {
				fmt.Fprintf(&b, "  Excluded %d anti-aliased pixels\n", t.IgnoredAAPixels)
			}
			if t.FocusPNG != "" {
				fmt.Fprintf(&b, "  Focus  %s\n  Full   %s\n", term.Cyan(singleLine(t.FocusPNG)), singleLine(t.DiffPNG))
			}
		}
	}
	b.WriteString(r.Analysis.Render(false))
	if r.Comment != "" {
		fmt.Fprintf(&b, "\nPR comment · %s\n", singleLine(r.Comment))
	}
	return b.String()
}

func singleLine(s string) string {
	s = strings.ReplaceAll(strings.ReplaceAll(s, "##[", "# ["), "::", ": :")
	return strings.Map(func(c rune) rune {
		if unicode.IsControl(c) || unicode.Is(unicode.Cf, c) {
			return ' '
		}
		return c
	}, s)
}

var repoName = regexp.MustCompile(`^[A-Za-z0-9_-]+/[A-Za-z0-9_.-]+$`)
var runNumber = regexp.MustCompile(`^[0-9]+$`)

func workflowLink() string {
	repo, id := os.Getenv("GITHUB_REPOSITORY"), os.Getenv("GITHUB_RUN_ID")
	if server := os.Getenv("GITHUB_SERVER_URL"); server != "" && server != "https://github.com" {
		return ""
	}
	if !repoName.MatchString(repo) || !runNumber.MatchString(id) {
		return ""
	}
	return fmt.Sprintf("[Workflow run %s](https://github.com/%s/actions/runs/%s)", id, repo, id)
}

func Markdown(r Report) string {
	var b strings.Builder
	fmt.Fprintf(&b, "## Visual diff · %s\n\n", r.headline())
	if len(r.Results) == 0 {
		for _, t := range r.Selected {
			fmt.Fprintf(&b, "- %s\n", githubx.EscapeInlineCode(singleLine(t.ID)))
		}
	} else {
		fmt.Fprintf(&b, "%s\n\n", r.limits())
	}
	if link := workflowLink(); link != "" {
		fmt.Fprintf(&b, "%s\n\n", link)
	}
	if r.Error != "" {
		fmt.Fprintf(&b, "%s\n\n", githubx.EscapeMarkdownText(r.Error))
	}
	if s := r.coverage(); s != "" {
		fmt.Fprintf(&b, "%s\n\n", s)
	}
	if r.Errors > 0 {
		b.WriteString("Check the run log for capture errors before reviewing the screenshots.\n\n")
	}
	for i, t := range r.Results {
		showError := t.Status == "error" && strings.TrimSpace(t.Message) != ""
		showRegions := t.Status == "fail" && len(t.Regions) > 0
		if !showError && !showRegions && t.SizeChange == nil {
			continue
		}
		fmt.Fprintf(&b, "### Target %d · %s\n\n", i+1, githubx.EscapeInlineCode(singleLine(t.ID)))
		if showError {
			fmt.Fprintf(&b, "%s\n\n", githubx.EscapeMarkdownInline(singleLine(t.Message)))
		}
		if t.SizeChange != nil {
			fmt.Fprintf(&b, "%s\n\n", resizeNote(t.SizeChange))
		}
		if !showRegions {
			continue
		}
		for _, region := range t.Regions[:min(3, len(t.Regions))] {
			fmt.Fprintf(&b, "> %s  \n", describe(region, t.DiffPixels))
		}
		if t.RegionCount > 3 {
			fmt.Fprintf(&b, "> %d more regions in the full diff\n", t.RegionCount-3)
		}
		if t.FocusPNG != "" {
			fmt.Fprintf(&b, "\nCompare base, head and diff from left to right in %s.\n\n", githubx.EscapeInlineCode(filepath.Base(t.FocusPNG)))
		}
	}
	if len(r.Results) > 0 {
		b.WriteString("\n| Target | Status | Diff pixels | Mismatch |\n| --- | --- | ---: | ---: |\n")
		for _, t := range r.Results {
			measurement := fmt.Sprintf("%d | %.3f%%", t.DiffPixels, t.MismatchRatio*100)
			if t.Status == "new" || t.Status == "error" {
				measurement = "n/a | n/a"
			}
			fmt.Fprintf(&b, "| %s | %s | %s |\n",
				githubx.EscapeInlineCodeTableCell(singleLine(t.ID)),
				githubx.EscapeInlineCodeTableCell(singleLine(t.Status)), measurement)
		}
	}
	if len(r.ChangedUIFiles) > 0 {
		b.WriteString("\nChanged UI files · ")
		for i, f := range r.ChangedUIFiles {
			if i > 0 {
				b.WriteString(", ")
			}
			b.WriteString(githubx.EscapeInlineCode(singleLine(f)))
		}
		b.WriteString("\n")
	}
	b.WriteString(r.Analysis.Render(true))
	return b.String()
}
