package main

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func exampleReport(base, head, source string, n int, changes []change) report {
	row := coverage{Path: "demo.py", Function: "inc", Inputs: n, Compared: n, Changes: len(changes)}
	status := "unchanged"
	if len(changes) > 0 {
		row.Path, row.Function = changes[0].Path, changes[0].Function
		status = "changed"
	}
	return report{Command: "prove", Base: base, Head: head, Status: status, Compared: n, Sources: map[string]int{source: n}, Changes: changes, Targets: 1, Exercised: 1, Coverage: []coverage{row}}
}

func TestCoverageCannotClaimCleanOnMissingOrContradictoryEvidence(t *testing.T) {
	control := true
	base, head := strings.Repeat("a", 40), strings.Repeat("b", 40)
	for name, mutate := range map[string]func(*report){
		"absent coverage": func(r *report) { r.Targets = 0; r.Coverage = nil },
		"no usable call":  func(r *report) { r.Targets++; r.Coverage = append(r.Coverage, coverage{Path: "x", Function: "f"}) },
		"duplicate target": func(r *report) {
			r.Targets++
			r.Exercised++
			r.Coverage[0].Compared = 1
			r.Coverage = append(r.Coverage, r.Coverage[0])
		},
		"understated inputs":        func(r *report) { r.Coverage[0].Inputs-- },
		"missing changes":           func(r *report) { r.Coverage[0].Changes = 1 },
		"inflated comparisons":      func(r *report) { r.Coverage[0].Compared-- },
		"incorrect exercised count": func(r *report) { r.Exercised = 2 },
		"negative source":           func(r *report) { r.Sources = map[string]int{"generated": 3, "test": -1} },
		"missing source":            func(r *report) { r.Sources = nil },
		"replay in comparison":      func(r *report) { r.Sources = map[string]int{"replay": 2} },
		"unapproved model":          func(r *report) { r.Sources = map[string]int{"ai": 2} },
	} {
		t.Run(name, func(t *testing.T) {
			s := evaluate([]entry{{ID: "private", Control: &control, Source: "Control"}}, func(_ context.Context, q request) (response, error) {
				if q.Task == "verify" {
					return response{Base: base, Head: head, BaseTest: "pass", HeadTest: "pass"}, nil
				}
				r := exampleReport(base, head, "generated", 2, []change{})
				mutate(&r)
				zero := 0
				return response{Exit: &zero, Report: r}, nil
			})
			if s.Controls != 1 || s.Unresolved != 1 || s.P50 != 120000 {
				t.Fatal(s)
			}
		})
	}
}

func TestReplayEvidenceBoundToWitness(t *testing.T) {
	argv := []string{"ci-kit", "prove", "--trust"}
	token := base64.RawURLEncoding.EncodeToString([]byte(`{"path":"a.py","function":"inc","args":[]}`))
	c := change{Path: "a.py", Function: "inc", Input: call{Args: []any{}}, Before: map[string]any{"kind": "return", "value": 0}, After: map[string]any{"kind": "return", "value": 1}, Replay: strings.Join(argv, " ") + " --replay " + token}
	original := exampleReport("base", "head", "generated", 1, []change{c})
	for name, mutate := range map[string]func(*report){
		"different target":            func(r *report) { r.Coverage[0].Function = "different" },
		"generated instead of replay": func(r *report) { r.Sources = map[string]int{"generated": 1} },
		"missing change":              func(r *report) { r.Coverage[0].Changes = 0 },
	} {
		t.Run(name, func(t *testing.T) {
			var s summary
			got := s.hit(func(_ context.Context, q request) (response, error) {
				if q.Task != "run" {
					t.Fatal("invalid replay reached judge")
				}
				r := exampleReport("base", "head", "replay", 1, []change{c})
				mutate(&r)
				one := 1
				return response{Exit: &one, Report: r}, nil
			}, "private", argv, nil, original)
			if got || s.InvalidReplays != 1 {
				t.Fatal(s)
			}
		})
	}
}

func TestStrictOracleProtocol(t *testing.T) {
	for _, in := range []string{`{}`, `{"relevant":null}`, `{"relevant":false,"relevant":true}`, `{"relevant":true,"Relevant":false}`, `{"relevant":true,"base_test":"pass"}`} {
		if _, err := oracleResponse("judge", []byte(in)); err == nil {
			t.Fatal("accepted incomplete or ambiguous judgment")
		}
	}
	if j, err := oracleResponse("judge", []byte(`{"relevant":false}`)); err != nil || j.Relevant {
		t.Fatal("rejected explicit negative judgment")
	}
	if _, err := oracleResponse("verify", []byte(`{"base_test":"pass"}`)); err == nil {
		t.Fatal("missing confirmation status")
	}
	for _, in := range []string{`{"id":"case","control":false,"control":true,"source":"Control"}`, `{"id":"case","control":false,"source":"Go","Source":"BugsJS"}`} {
		if _, err := loadIndex([]byte(in), fmt.Sprintf("%x", sha256.Sum256([]byte(in)))); err == nil {
			t.Fatal("accepted ambiguous index")
		}
	}
}

func TestImageCannotCrossCases(t *testing.T) {
	for _, dup := range []string{"public", "oracle", "cross"} {
		image := func(s string) string { return "sha256:" + strings.Repeat(s, 64) }
		a, b := pair{image("a"), image("b")}, pair{image("c"), image("d")}
		switch dup {
		case "public":
			b.Public = a.Public
		case "oracle":
			b.Oracle = a.Oracle
		case "cross":
			b.Public = a.Oracle
		}
		data, err := json.Marshal(map[string]pair{"x": a, "y": b})
		if err != nil {
			t.Fatal(err)
		}
		if _, err = dockerRunner([]entry{{ID: "x"}, {ID: "y"}}, data, fmt.Sprintf("%x", sha256.Sum256(data))); err == nil {
			t.Fatal("shared image", dup)
		}
	}
}

func TestQualificationNeverCountsReversedOrAmbiguousPairs(t *testing.T) {
	b, h := strings.Repeat("a", 40), strings.Repeat("b", 40)
	control := true
	rows := []entry{}
	for _, id := range []string{"original", "reversed", "missing", "mixed", "excluded"} {
		rows = append(rows, entry{ID: id, Source: "Control", Control: &control})
	}
	s := evaluate(rows, func(_ context.Context, q request) (response, error) {
		if q.Task == "verify" {
			r := response{Base: b, Head: h, BaseTest: "pass", HeadTest: "pass"}
			switch q.ID {
			case "reversed":
				r.Base, r.Head = h, b
			case "mixed":
				r.Base = strings.Repeat("d", 64)
			case "missing":
				r.HeadTest = ""
			case "excluded":
				r.HeadTest = "unconfirmed"
			}
			return r, nil
		}
		if q.ID != "original" {
			t.Fatal("invalid pair reached comparison")
		}
		code := 0
		return response{Exit: &code, Report: exampleReport(b, h, "generated", 1, []change{})}, nil
	})
	if s.Controls != 1 || s.Excluded != 1 || s.InfraErrors != 3 {
		t.Fatal(s)
	}
}
