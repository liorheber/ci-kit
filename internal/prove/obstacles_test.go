package prove

import (
	"strings"
	"testing"
)

func TestProbeObstacle(t *testing.T) {
	for _, tc := range []struct {
		left, right any
		want        string
	}{
		{"go_argument", "go_argument", "go_argument"},
		{"go_receiver", "go_receiver", "go_receiver"},
		{"go_snapshot", "go_snapshot", "go_snapshot"},
		{"go_result", "go_result", "go_result"},
		{"go_stream_timeout", "go_stream_timeout", "go_stream"},
		{"go_receiver", "go_result", "unsupported"},
		{"private", "private", "unsupported"},
		{[]string{"private"}, []string{"private"}, "unsupported"},
	} {
		got := probeObstacle(Outcome{Kind: "unsupported", Value: tc.left}, Outcome{Kind: "unsupported", Value: tc.right})
		if got != tc.want {
			t.Fatal(got)
		}
	}
	if probeObstacle(Outcome{Kind: "return"}, Outcome{Kind: "unsupported"}) != "asymmetric_unsupported" {
		t.Fatal("lost asymmetry")
	}
}

func TestFXObstacles(t *testing.T) {
	x := newTestFXBridge(t, nil).agent
	in := Input{Args: []any{7}, Source: "ai"}
	target := Target{Path: "calc.py", Name: "count"}
	x.plan.previous = []Case{{Path: target.Path, Function: target.Name, Input: in}}
	x.plan.feedback = []callFeedback{{Status: "unconfirmed"}}
	x.responding = x.plan
	x.blocked(&x.Coverage[0], target, in, "invalid_fixture")
	x.blocked(&x.Coverage[0], target, Input{Source: "generated"}, "base_rejected")
	req := string(x.prompt())
	if !strings.Contains(req, `"obstacles":{"base_rejected":1,"invalid_fixture":1}`) || !strings.Contains(req, `"feedback":[{"status":"invalid_fixture"}]`) {
		t.Fatal(req)
	}
}
