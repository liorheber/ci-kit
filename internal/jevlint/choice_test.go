package jevlint

import (
	"testing"

	"github.com/liorheber/ci-kit/internal/config"
)

func TestChoiceAndScoreGating(t *testing.T) {
	failScore := 1.5
	conf := 0.9
	score := 2.0
	low := 0.4
	rules := []config.JevRule{
		{ID: "q", Type: "choice", Message: "unbounded", FailThreshold: f64(0.85), WarnThreshold: f64(0.65), FailChoices: []string{"unbounded"}},
		{ID: "risk", Type: "score", Message: "risky", FailThreshold: f64(0.85), WarnThreshold: f64(0.65), FailScore: &failScore},
		{ID: "quiet", Type: "choice", Message: "quiet", FailThreshold: f64(0.85), WarnThreshold: f64(0.65), FailChoices: []string{"unbounded"}},
	}
	findings := findingsFromAnswers(rules, map[string]Answer{
		"q":     {Type: "choice", Choice: "unbounded", Confidence: &conf},
		"risk":  {Type: "score", Score: &score, Confidence: &conf},
		"quiet": {Type: "choice", Choice: "bounded", Confidence: &conf},
	})
	if len(findings) != 2 {
		t.Fatalf("findings=%#v", findings)
	}
	quiet := findingsFromAnswers([]config.JevRule{rules[0]}, map[string]Answer{
		"q": {Type: "choice", Choice: "unbounded", Confidence: &low},
	})
	if len(quiet) != 0 {
		t.Fatalf("low confidence should stay quiet: %#v", quiet)
	}
}
