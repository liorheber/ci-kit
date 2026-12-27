package prove

import (
	"fmt"
	"strings"
)

func Human(r Report) string {
	var b strings.Builder
	fmt.Fprintf(&b, "prove %s  %s → %s  ·  %d calls compared  ·  %d changes  ·  %d ms\n", r.Status, r.Base[:12], r.Head[:12], r.Compared, len(r.Changes), r.DurationMS)
	if r.SavedContract > 0 {
		fmt.Fprintf(&b, "  saved %d calls with base expectations for review\n", r.SavedContract)
	}
	if g := r.Gate; g != nil {
		fmt.Fprintf(&b, "  gate %s · %q from base · %d/%d verified · %s\n", g.Status, g.Path, g.Verified, g.Required, g.Scope)
		for _, check := range g.Cases {
			if check.Status == "incomplete" || check.Status == "changed" {
				fmt.Fprintf(&b, "  line %d · %q · %q · %s %s\n", check.Line, check.Path, check.Function, check.Status, check.Reason)
				if check.Expected != nil {
					fmt.Fprintf(&b, "    expected %s · base %s\n", check.Expected, encode(check.Actual))
				}
				if check.Replay != "" {
					fmt.Fprintf(&b, "    %s\n", check.Replay)
				}
			}
		}
	}
	if r.BaseImage != "" && r.HeadImage != r.BaseImage {
		fmt.Fprintf(&b, "  different runtime images · base %s · head %s\n", r.BaseImage, r.HeadImage)
	}
	if r.Targets > 0 {
		fmt.Fprintf(&b, "  %d/%d targets exercised\n", r.Exercised, r.Targets)
		for _, c := range r.Coverage {
			if c.Compared == 0 {
				fmt.Fprintf(&b, "  untested %q · %q\n", c.Path, c.Function)
			}
		}
	}
	for _, c := range r.Coverage {
		if via := c.EnteredVia; via != nil {
			fmt.Fprintf(&b, "  %q · %q entered through %q · %q on both revisions (no direct comparison)\n", c.Path, c.Function, via.Path, via.Function)
		}
	}
	for _, hit := range r.LineCoverage {
		language := "Python"
		if plainJS(hit.Path) {
			language = "JavaScript"
		}
		fmt.Fprintf(&b, "  %q · edited %s lines observed on base %v · head %v\n", hit.Path, language, hit.Base, hit.Head)
		if via := hit.VerifiedCaller; via != nil {
			fmt.Fprintf(&b, "    verified through %q · %q\n", via.Path, via.Function)
		}
	}
	if a := r.AI; a != nil {
		fmt.Fprintf(&b, "  AI inputs · %s / %s · %s · %d rounds · %d calls compared\n", a.Provider, a.Model, a.Status, len(a.Rounds), r.Sources["ai"])
		if a.Agent != "" {
			writeInvestigation(&b, a)
		}
	}
	if e := r.Exploration; e != nil {
		fmt.Fprintf(&b, "  exploration · %d of %d calls compared · %d changes\n", e.Compared, e.Attempts, e.Changes)
	}
	if d := r.Decisions; d != nil {
		fmt.Fprintf(&b, "  advisory review · %s · %s\n", d.Provider, d.Status)
		for _, a := range d.Reviews {
			c := r.Changes[a.ChangeIndex]
			fmt.Fprintf(&b, "  review %.2f · %q · %q · %s\n", a.ReviewScore, c.Path, c.Function, effect(c))
		}
	}
	if r.SavedInputs > 0 {
		fmt.Fprintf(&b, "  saved %d calls\n", r.SavedInputs)
	}
	if r.Status == "preview" {
		if plan := r.BaseProject; plan != nil {
			for _, w := range plan.Workloads {
				fmt.Fprintf(&b, "  base workload to review · --record %q\n", w)
			}
		}
		for _, check := range r.InputChecks {
			fmt.Fprintf(&b, "  %q · %q · %d calls · base %s · head %s\n", check.Path, check.Function, check.Calls, check.Base, check.Head)
		}
		for _, p := range r.Files {
			fmt.Fprintf(&b, "  %q\n", p)
		}
	}
	for _, c := range r.Changes {
		label := "PR description unavailable"
		if c.Mentioned != nil {
			label = "no mention found"
			if *c.Mentioned {
				label = "possible PR mention " + encode(c.Evidence)
			}
		}
		if smallNumericChange(c) {
			label += " · small numeric difference"
		}
		fmt.Fprintf(&b, "\n%q · %q · %s\n  input   %s\n  base    %s\n  head    %s\n  %s\n", c.Path, c.Function, label, encode(c.Input), encode(c.Before), encode(c.After), c.Replay)
	}
	for _, short := range r.Reductions {
		fmt.Fprintf(&b, "  shorter input for changes[%d]  %s\n  %s\n", short.ChangeIndex, encode(short.Input), short.Replay)
	}
	for _, s := range r.Skipped {
		fmt.Fprintf(&b, "  skipped %d · %q %q · %s\n", s.Count, s.Path, s.Function, s.Reason)
	}
	return b.String()
}

func writeInvestigation(b *strings.Builder, a *AIReport) {
	fmt.Fprintf(b, "  agent %s · %d/%d targets exercised", a.Agent, a.Exercised, a.Eligible)
	if a.StopReason != "" {
		fmt.Fprintf(b, " · %s", a.StopReason)
	}
	b.WriteByte('\n')
	for i, round := range a.Rounds {
		fmt.Fprintf(b, "    round %d", i+1)
		if round.Strategy != "" {
			fmt.Fprintf(b, " · %s", round.Strategy)
		}
		if round.Inspected > 0 {
			fmt.Fprintf(b, " · files inspected %d", round.Inspected)
		}
		if round.Proposed > 0 {
			fmt.Fprintf(b, " · %d/%d accepted", round.Accepted, round.Proposed)
			if round.Rejected > 0 {
				fmt.Fprintf(b, " · %d rejected", round.Rejected)
			}
			if round.Duplicates > 0 {
				fmt.Fprintf(b, " · %d repeated", round.Duplicates)
			}
			if round.Limited > 0 {
				fmt.Fprintf(b, " · %d over limit", round.Limited)
			}
			if round.Configured > 0 {
				fmt.Fprintf(b, " · %d configured", round.Configured)
			}
			fmt.Fprintf(b, " · %d compared · %d changed", round.Compared, round.Changes)
		}
		if len(round.Feedback) > 0 {
			statuses := make([]string, len(round.Feedback))
			for j, f := range round.Feedback {
				statuses[j] = f.Status
			}
			fmt.Fprintf(b, " · feedback %s", strings.Join(statuses, ", "))
		}
		fmt.Fprintf(b, " · %d ms\n", round.DurationMS)
	}
}
