package cidoctor

import (
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"

	"github.com/liorheber/ci-kit/internal/review"
)

type Analysis struct {
	Source    string     `json:"source,omitempty"`
	Rules     string     `json:"rules"`
	Jev       *provider  `json:"jev,omitempty"`
	Scores    *Scores    `json:"scores,omitempty"`
	LLM       *provider  `json:"llm,omitempty"`
	Diagnosis *Diagnosis `json:"diagnosis,omitempty"`
	Skipped   string     `json:"skipped,omitempty"`
}

type Scores struct {
	Retry float64 `json:"retry"`
	Fix   float64 `json:"fix"`
}

type Diagnosis struct {
	Cause          string `json:"cause"`
	Recommendation string `json:"recommendation"`
	SuggestedFix   string `json:"suggested_fix"`
	Verification   string `json:"verification"`
}

// Send a bounded view of the evidence, never the full log or ledger.
type evidence struct {
	Source     []string  `json:"source,omitempty"`
	Attempt    int       `json:"attempt"`
	Conclusion string    `json:"conclusion"`
	Failures   []failure `json:"failures"`
	Omitted    int       `json:"omitted,omitempty"`
	History    *Outcomes `json:"related_attempts,omitempty"`
}
type failure struct {
	Job      string   `json:"job,omitempty"`
	Step     string   `json:"step,omitempty"`
	Category string   `json:"category"`
	Evidence string   `json:"evidence"`
	Details  []string `json:"details,omitempty"`
}

func maskKeys(text string) string {
	for _, k := range []string{"OPENAI_API_KEY", "ANTHROPIC_API_KEY", "AI_GATEWAY_API_KEY", "TYPESAFE_API_KEY", "JEV_API_KEY", "GITHUB_TOKEN", "GH_TOKEN", "INPUT_GITHUB_TOKEN"} {
		if key := strings.TrimSpace(os.Getenv(k)); key != "" {
			text = strings.ReplaceAll(text, key, "***")
		}
	}
	return text
}

var diagnosticLine = regexp.MustCompile(`(?i)\b([a-z0-9_]*(?:error|exception)|panic|fatal|failed|failure|expected|actual|got|want|caused by|traceback|undefined|cannot|mismatch|denied)\b|\.[a-z]{1,6}:\d+`)

// Extract bounded diagnostics, ignoring GitHub's echoed script and environment.
func details(log, primary string) []string {
	var lines []string
	script := false
	for log != "" && len(lines) < 5 {
		line, rest, _ := strings.Cut(log, "\n")
		log = rest
		line = logLine(line)
		if strings.HasPrefix(line, "##[group]Run ") {
			script = true
		}
		if script {
			script = line != "##[endgroup]"
			continue
		}
		line = strings.TrimSpace(strings.TrimPrefix(line, "##[error]"))
		if len(line) > 4096 || strings.HasPrefix(line, "##[") || !diagnosticLine.MatchString(line) {
			continue
		}
		line = clean(line)
		if line != "[redacted]" && line != primary && !slices.Contains(lines, line) {
			lines = append(lines, line)
		}
	}
	return lines
}

func (r *Report) assess(opt Options, source func() (string, []string)) {
	if !opt.AI || len(r.Findings) == 0 {
		return
	}
	a := &Analysis{Rules: r.Decision}
	r.Analysis = a
	state := evidence{Attempt: r.Attempt, Conclusion: r.Conclusion}
	if r.Memory != nil {
		state.History = &r.Memory.Outcomes
	}
	useful := false
	for _, f := range r.Findings {
		if len(state.Failures) >= 6 {
			state.Omitted++
			continue
		}
		state.Failures = append(state.Failures, failure{maskKeys(f.Job), maskKeys(f.Step), f.Category, maskKeys(f.Evidence), f.details})
		if len(f.details) > 0 || f.Evidence != "" && f.Evidence != "[redacted]" && !strings.HasPrefix(f.Evidence, "Process completed with exit code") {
			useful = true
		}
	}
	if !useful {
		a.Skipped = "No usable diagnostics."
	} else {
		client := review.Client(opt.transport)
		a.Jev = review.Select(opt.Jev, opt.JevModel, true)
		a.LLM = review.Select(opt.LLM, opt.Model, false)
		if opt.Source && a.LLM == nil {
			a.LLM = &provider{Name: "auto", Error: "missing API key for source review"}
		}
		if a.Jev == nil && a.LLM == nil {
			a.Skipped = "No model API key configured."
		}
		// Only the LLM receives optional source. Neither provider sees the other verdict.
		if a.Jev != nil && a.Jev.Error == "" {
			a.Scores = score(a.Jev, client, state)
			if a.Scores == nil {
				a.Jev.Error = "request failed or invalid scores"
			}
		}
		if a.LLM != nil && a.LLM.Error == "" {
			if opt.Source {
				a.Source, state.Source = source()
			}
			a.Diagnosis, a.LLM.Error = explain(a.LLM, client, state)
		}
	}
	if r.Decision == "review" {
		return
	}
	var reason string
	switch {
	case a.Skipped != "" || a.Jev != nil && a.Scores == nil || a.LLM != nil && a.Diagnosis == nil:
		reason = "Model checks are incomplete. Review the local findings before acting."
	case state.Omitted > 0:
		reason = "Only part of this run fit in the model review. Check all failures."
	case a.Diagnosis != nil && a.Diagnosis.Recommendation != r.Decision:
		reason = "The model recommendation differs from the local findings."
	case a.Scores != nil && !a.Scores.supports(r.Decision):
		reason = "Jev did not find enough evidence for the proposed action."
	}
	if reason != "" {
		r.Decision, r.Reason = "review", reason
	}
}

func (s Scores) supports(decision string) bool {
	return decision == "rerun" && s.Retry >= 0.8 && s.Fix <= 0.2 ||
		decision == "fix" && s.Fix >= 0.8 && s.Retry <= 0.2
}

func (a *Analysis) render(b *strings.Builder, markdown bool) {
	if a == nil {
		return
	}
	heading := "Model review"
	if markdown {
		heading = "### " + heading
	}
	fmt.Fprintf(b, "\n%s\n\n", heading)
	if a.Skipped != "" {
		fmt.Fprintln(b, a.Skipped)
		return
	}
	display := func(s string) string {
		if markdown {
			return literal(s)
		}
		return s
	}
	if a.Source != "" {
		fmt.Fprintf(b, "Source · %s\n\n", display(a.Source))
	}
	for _, p := range []*provider{a.Jev, a.LLM} {
		if p == nil {
			continue
		}
		fmt.Fprintf(b, "%s  ", display(strings.TrimSpace(p.Name+" "+p.Model)))
		switch {
		case p.Error != "":
			fmt.Fprintf(b, "Unavailable · %s\n\n", p.Error)
		case p == a.Jev:
			fmt.Fprintf(b, "Jev scores · safe retry %.0f%% · code fix %.0f%%\n\n", 100*a.Scores.Retry, 100*a.Scores.Fix)
		default:
			d := a.Diagnosis
			fmt.Fprintf(b, "Recommends %s\n\nLikely cause · %s\n\nSuggested fix · %s\n\nVerify · %s\n", d.Recommendation, display(d.Cause), display(d.SuggestedFix), display(d.Verification))
		}
	}
}
