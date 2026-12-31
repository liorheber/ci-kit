package jevlint

import (
	"fmt"

	"github.com/liorheber/ci-kit/internal/config"
)

// RuleTrace is built at the check itself. A clean result and a rule that
// never saw an eligible file must remain distinguishable.
type RuleTrace struct {
	RuleID        string  `json:"rule_id"`
	Kind          string  `json:"kind"`
	Status        string  `json:"status"`
	Files         int     `json:"files"`
	SelectedFiles int     `json:"selected_files,omitempty"`
	Findings      int     `json:"findings"`
	Reason        string  `json:"reason,omitempty"`
	Witness       string  `json:"witness,omitempty"`
	WarnThreshold float64 `json:"warn_threshold,omitempty"`
	FailThreshold float64 `json:"fail_threshold,omitempty"`
}

func traces(n int, kind string, id func(int) string) []RuleTrace {
	entries := make([]RuleTrace, n)
	for i := range entries {
		name := id(i)
		if name == "" {
			name = fmt.Sprintf("%s[%d]", kind, i)
		}
		entries[i] = RuleTrace{RuleID: name, Kind: kind, Status: "skipped", Reason: "out_of_scope"}
	}
	return entries
}

func (t *RuleTrace) check() {
	if t.Files == 0 {
		t.Status, t.Reason = "pass", ""
	}
	t.Files++
}

func (t *RuleTrace) finding(f Finding, evidence, fix string, detailed bool) Finding {
	t.Status = "matched"
	t.Findings++
	if detailed {
		if f.RuleID == "" {
			f.RuleID = t.RuleID
		}
		f.Kind, f.Evidence, f.Remediation = t.Kind, evidence, fix
	}
	return f
}

const incompleteDecision = "Incomplete decision response"

func (r *Report) traceDecisions(rules []config.JevRule, matches map[string]*decisionMatch, findings []Finding) {
	byRule := make(map[string]*Finding, len(findings))
	for i := range findings {
		byRule[findings[i].RuleID] = &findings[i]
	}
	results := make(map[string]RuleEval, len(r.JevResults))
	for _, res := range r.JevResults {
		results[res.RuleID] = res
	}
	for _, rule := range rules {
		match, eligible := matches[rule.ID]
		t := RuleTrace{RuleID: rule.ID, Kind: "decision", Status: "pass", WarnThreshold: rule.EffectiveWarnThreshold(), FailThreshold: rule.EffectiveFailThreshold()}
		if eligible {
			t.Files = match.files
			t.SelectedFiles = match.selected
		}
		if !eligible {
			t.Status, t.Reason = "skipped", "out_of_scope"
		} else if match.partial {
			t.Status, t.Reason, t.Files = "skipped", "partial_diff", 0
		} else if r.JevSkipped {
			t.Status, t.Files, t.Reason = "skipped", 0, r.SkipReason
		} else if _, evaluated := results[rule.ID]; !evaluated && r.Error != "" {
			t.Status, t.Files, t.Reason = "error", 0, "provider_error"
		} else if f := byRule[rule.ID]; f != nil {
			threshold := rule.EffectiveFailThreshold()
			if f.Severity == "warning" {
				threshold = rule.EffectiveWarnThreshold()
			}
			evidence := fmt.Sprintf("%s threshold %.3f", f.Severity, threshold)
			fix := "Review this judgment against the diff before changing code."
			res := results[rule.ID]
			if rule.Type == "noul" {
				if len(res.Questions) == 0 || rule.MultiQuestion() && len(res.Questions) != len(rule.Questions) {
					evidence = incompleteDecision
					fix = "Check provider compatibility and retry the decision."
				} else {
					f.Message = rule.Message
					evidence = fmt.Sprintf("Score %.3f · %s", res.Score, evidence)
					if rule.Combine == "all" {
						evidence = fmt.Sprintf("Lowest condition score %.3f · %s", res.Score, evidence)
						fix = "Verify each condition against the changed code and tests."
					} else if len(res.Questions) > 1 {
						// Identify the largest term in the weighted average,
						// so reviewers can verify its evidence first.
						var largest QuestionScore
						total := 0.0
						for _, q := range res.Questions {
							total += q.Weight
							if q.Weight*q.Value > largest.Weight*largest.Value {
								largest = q
							}
						}
						contribution := largest.Weight * largest.Value / total
						fix = fmt.Sprintf("Check the largest contribution first (%.3f points). %s", contribution, largest.Question)
					}
				}
			}
			*f = t.finding(*f, evidence, fix, true)
		}
		r.Trace = append(r.Trace, t)
	}
}
