package prove

import (
	"strings"
	"testing"
)

func TestHumanInvestigation(t *testing.T) {
	r := Report{
		Base: "123456789abc", Head: "123456789def", Sources: map[string]int{"ai": 2},
		AI: &AIReport{
			Agent: "fx", Provider: "vercel", Model: "model", Eligible: 3, Exercised: 1,
			Status: "complete", StopReason: "round_limit",
			Rounds: []AIRound{
				{Strategy: "inspect", Inspected: 2, DurationMS: 11},
				{
					Strategy: "guard", Proposed: 3, Accepted: 2, Duplicates: 1, Configured: 1,
					Compared: 2, Changes: 1, DurationMS: 42,
					Feedback: []callFeedback{{Status: "base_rejected"}, {Status: "changed", Head: []int{13}}},
				},
			},
		},
	}
	got := Human(r)
	for _, want := range []string{
		"agent fx · 1/3 targets exercised · round_limit",
		"round 1 · inspect · files inspected 2 · 11 ms",
		"round 2 · guard · 2/3 accepted · 1 repeated · 1 configured · 2 compared · 1 changed",
		"feedback base_rejected, changed · 42 ms",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in %s", want, got)
		}
	}
}

func TestHumanInvestigationWithoutAction(t *testing.T) {
	r := Report{Base: "123456789abc", Head: "123456789def", AI: &AIReport{
		Agent: "fx", Status: "selection_timeout", Eligible: 1, Rounds: []AIRound{{DurationMS: 1000}},
	}}
	got := Human(r)
	if !strings.Contains(got, "selection_timeout") || !strings.Contains(got, "agent fx · 0/1 targets exercised\n    round 1 · 1000 ms\n") {
		t.Fatal(got)
	}
	r.AI.Agent = ""
	got = Human(r)
	if strings.Contains(got, "agent ") || strings.Contains(got, "round 1") || !strings.Contains(got, "AI inputs") {
		t.Fatal(got)
	}
}
