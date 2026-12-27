package prove

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestRejectionKind(t *testing.T) {
	for _, tc := range []struct {
		ext   string
		value any
		want  string
	}{
		{"py", "KeyError", "missing_key"},
		{"js", "RangeError", "domain"},
		{"ts", "TypeError", "type"},
		{"go", map[string]any{"error": "private"}, "returned_error"},
		{"go", map[string]any{"panic": "runtime error: slice bounds out of range [:3] with length 1"}, "bounds"},
		{"go", map[string]any{"panic": "private"}, "panic"},
		{"go", map[string]any{"panic": []string{"secret"}}, "other"},
		{"js", map[string]any{"panic": "private"}, "other"},
		{"py", "KeyError: secret", "other"},
	} {
		if got := rejectionKind("example."+tc.ext, Outcome{Kind: "throw", Value: tc.value}); got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.ext, got, tc.want)
		}
	}
}

func TestFXRepairsRejectedInput(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("requires python3")
	}
	planner := func(_ context.Context, data []byte) ([]byte, error) {
		var q fxRequest
		if err := json.Unmarshal(data, &q); err != nil {
			return nil, err
		}
		if q.Round == 1 {
			return json.Marshal(fxAction{"guard", false, []string{`{"path":"calc.py","function":"count","args":[[3]]}`}})
		}
		if len(q.Feedback) != 1 || q.Feedback[0].Status != "base_rejected" || q.Feedback[0].Rejection != "bounds" || len(q.Feedback[0].Base)+len(q.Feedback[0].Head) > 0 || len(q.Targets) != 1 || q.Targets[0].Rejections["bounds"] != 1 || q.Targets[0].Compared != 0 || strings.Contains(string(data), "private") || strings.Contains(string(data), "IndexError") {
			t.Fatalf("unsafe or missing rejection evidence: %s", data)
		}
		return json.Marshal(fxAction{"boundary", false, []string{`{"path":"calc.py","function":"count","args":[[3,4]]}`}})
	}
	x := newTestFXBridge(t, planner).agent
	x.Sources = map[string]int{}
	x.frontiers = map[*Coverage]*frontier{}
	x.roots = [2]string{t.TempDir(), t.TempDir()}
	for i, op := range []string{"1", "0"} {
		src := "def count(xs):\n    if len(xs)<2: raise IndexError('private')\n    return xs[" + op + "]\n"
		if err := os.WriteFile(filepath.Join(x.roots[i], "calc.py"), []byte(src), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for i := 0; i < 2; i++ {
		action := x.decide(x.ctx)
		if action == nil {
			t.Fatalf("no action: %+v", x.AI)
		}
		if _, err := x.probe([]byte(encode(action))); err != nil {
			t.Fatal(err)
		}
	}
	if x.Compared != 1 || len(x.Changes) != 1 || x.Changes[0].Replay == "" || x.Coverage[0].Obstacles["base_rejected"] != 1 || x.AI.Rounds[0].Compared != 0 || x.AI.Rounds[1].Changes != 1 {
		t.Fatalf("wrong evidence %+v", x.Report)
	}
}
