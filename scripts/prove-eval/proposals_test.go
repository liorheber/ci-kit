package main

import (
	"context"
	"crypto/sha256"
	"fmt"
	"strings"
	"testing"
)

func TestFrozenProposals(t *testing.T) {
	const row = `{"id":"a","source":"Control","control":true,"selection_ms":1200,"proposal_count":2}`
	const abstain = `{"id":"b","source":"BugsJS","control":false,"selection_ms":300,"proposal_count":0}`
	load := func(s string) ([]entry, error) {
		return loadIndex([]byte(s), fmt.Sprintf("%x", sha256.Sum256([]byte(s))))
	}
	for _, s := range []string{
		strings.Replace(row, `"selection_ms":1200,`, "", 1),
		strings.Replace(row, `"proposal_count":2`, `"proposal_count":-1`, 1),
		strings.Replace(row, `"proposal_count"`, `"ai_rounds":1,"proposal_count"`, 1),
		row + strings.Replace(abstain, `,"proposal_count":0`, "", 1),
	} {
		if _, err := load(s); err == nil {
			t.Fatal("invalid policy", s)
		}
	}
	rows, err := load(row + "\n" + abstain)
	if err != nil {
		t.Fatal(err)
	}
	for _, loaded := range []int{1, 2, 3} {
		s := evaluate(rows, func(ctx context.Context, r request) (response, error) {
			base, head := strings.Repeat(r.ID, 40), strings.Repeat("c", 40)
			if r.Task == "verify" {
				status := "pass"
				if r.ID == "b" {
					status = "assertion_failed"
				}
				return response{Base: base, Head: head, BaseTest: "pass", HeadTest: status}, nil
			}
			zero := 0
			report := report{Command: "prove", Base: base, Head: head, Status: "unchanged", Compared: 1, Changes: []change{}}
			flags := ""
			if r.ID == "a" {
				flags = " --proposals /opt/proposals.jsonl"
				report.ProposalsLoaded = loaded
				report.Sources = map[string]int{"proposed": 1}
			}
			if strings.Join(r.Argv, " ") != "ci-kit prove --trust --base "+base+" --head "+head+flags+" --json" {
				t.Fatal(r)
			}
			return response{Exit: &zero, Report: report}, nil
		})
		if s.InputPolicy != "default+proposals" || s.P50 < 1200 || s.Misses != 1 {
			t.Fatal(s)
		}
		if loaded == 2 {
			if s.ProposalsCompared != 1 || s.ProposalsLoaded != 2 || s.Unresolved != 0 || s.InfraErrors != 0 {
				t.Fatal(s)
			}
		} else if s.InfraErrors != 1 || s.Unresolved != 1 || s.P50 != 120000 {
			t.Fatal(s)
		}
	}
}
