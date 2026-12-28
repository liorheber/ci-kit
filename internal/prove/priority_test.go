package prove

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
)

type decisionStub func(*http.Request) (*http.Response, error)

func (f decisionStub) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestDecisionBoundary(t *testing.T) {
	for _, o := range []Options{{DecisionProvider: "typesafe"}, {AI: true, DecisionProvider: "auto"}, {AI: true, SharePRBody: true}, {AI: true, DecisionProvider: "vercel", SharePRBody: true}} {
		if o.validateDecision() == nil {
			t.Fatalf("accepted %+v", o)
		}
	}
	t.Setenv("TYPESAFE_API_KEY", "synthetic-key-only")
	p := prepareAI([]aiExcerpt{{Path: "app.py", Head: []string{"def send():", " return 1"}}})
	p.register(Target{Path: "app.py", Name: "send"}, 0)
	c := Change{Path: "app.py", Function: "send", Input: Input{Source: "recorded", Args: []any{"private-args"}}, Before: Outcome{Kind: "return", Value: "private-result"}, After: Outcome{Kind: "throw", Value: "private-error"}, Replay: "private-replay"}
	hidden := c
	hidden.Function = "private-symbol"
	run := comparison{Report: &Report{Coverage: []Coverage{{Path: c.Path, Function: c.Function}}, Changes: []Change{hidden, c, c}}, ctx: context.Background(), options: Options{AI: true, DecisionProvider: "typesafe"}, description: "mention-text"}
	original := encode(run.Changes)
	sent := 0
	reply := `{"answers":{"change_0_reachable":{"noul":1},"change_0_observable":{"noul":1},"change_0_contract":{"noul":0.5},"change_0_described":{"noul":1}}}`
	transport := decisionStub(func(r *http.Request) (*http.Response, error) {
		sent++
		data, err := io.ReadAll(r.Body)
		if err != nil {
			t.Fatal(err)
		}
		body := string(data)
		if strings.Contains(body, "private-") || !strings.Contains(body, "app.py") || strings.Contains(body, "mention-text") != run.options.SharePRBody || strings.Contains(body, "change_0_described") != run.options.SharePRBody || strings.Contains(body, "change_1_") {
			t.Error("unexpected data in provider request")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(reply))}, nil
	})
	for _, share := range []bool{false, true} {
		run.options.SharePRBody = share
		run.prioritize(p, transport)
		d := run.Decisions
		if d.Status != "complete" || len(d.Reviews) != 1 || d.Reviews[0].ChangeIndex != 1 || d.Reviews[0].ReviewScore != map[bool]float64{false: 0.75, true: 0.375}[share] {
			t.Fatal(d)
		}
	}
	reply = `{"answers":{}}`
	run.prioritize(p, transport)
	if run.Decisions.Status != "provider_failed" {
		t.Fatal(run.Decisions)
	}
	run.description = "password=filtered"
	run.prioritize(p, transport)
	if run.Decisions.Status != "context_excluded" || sent != 3 || encode(run.Changes) != original {
		t.Fatal(run.Decisions, sent)
	}
}
