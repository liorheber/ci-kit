package prove

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestFXActionEnvelope(t *testing.T) {
	for _, bad := range []string{
		`{"strategy":"stop","calls":[]}`,
		`{"strategy":"stop","calls":[],"inspect":null}`,
		`{"strategy":"inspect","inspect":false,"calls":[]}`,
		`{"strategy":"stop","inspect":false,"calls":["a"]}`,
		`{"strategy":"boundary","inspect":true,"calls":[]}`,
		`{"strategy":"stop","strategy":"inspect","inspect":true,"calls":[]}`,
		`{"strategy":"exec","calls":["a"],"inspect":false}`,
		`{"strategy":"stop","calls":[],"inspect":false,"tool":"shell"}`,
	} {
		if _, ok := decodeFXAction([]byte(bad)); ok {
			t.Errorf("accepted %s", bad)
		}
	}
}

func TestFXOptIn(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	for _, o := range []Options{
		{Agent: "fx"}, {AI: true, Agent: "fx", LLM: "off"}, {Agent: "other", AI: true},
		{Agent: "fx", AI: true, AIRounds: 7}, {Agent: "fx", AI: true, AIRounds: 2},
	} {
		if err := configureChooser(&o); err == nil {
			t.Fatal("enabled unconfigured agent")
		}
	}
}

// The same deterministic planner exercises the ordinary offline tests and the
// real fx binary when CI_KIT_TEST_FX points to a trusted installation.
func fxReflection(t *testing.T, binary string) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("requires python3")
	}
	var prompts []fxRequest
	const first = `{"path":"calc.py","function":"count","args":[1]}`
	const second = `{"path":"calc.py","function":"count","args":[2]}`
	const bad = `{"path":"other.py","function":"count","args":[9]}`
	b := newTestFXBridge(t, func(ctx context.Context, data []byte) ([]byte, error) {
		var q fxRequest
		if err := json.Unmarshal(data, &q); err != nil {
			return nil, err
		}
		prompts = append(prompts, q)
		if q.Round == 1 {
			return json.Marshal(fxAction{"guard", true, []string{bad, first, first}})
		}
		return json.Marshal(fxAction{"caller", false, []string{second}})
	})
	x := b.agent
	x.Sources = map[string]int{}
	x.options.Trust = true
	x.options.fxPath = binary
	x.roots = [2]string{t.TempDir(), t.TempDir()}
	x.ctx = withLineTrace(x.ctx, x.roots, []Edit{{"calc.py", 2, 1, 2, 1}}, false)
	x.frontiers = map[*Coverage]*frontier{}
	for i, op := range []string{">=", ">"} {
		if err := os.WriteFile(filepath.Join(x.roots[i], "calc.py"), []byte("def count(n):\n    return 'guest-private' if n "+op+" 2 else 'other-private'\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if binary != "" {
		x.investigate(x.plan)
	} else {
		for step := 0; step < 2; step++ {
			action := x.decide(x.ctx)
			if action == nil || len(action.Calls) != 2-step {
				t.Fatalf("unexpected action %+v, report %+v", action, x.AI)
			}
			if _, err := x.probe([]byte(`{"strategy":"inspect","inspect":true,"calls":[]}`)); err == nil {
				t.Fatal("accepted an unrequested action")
			}
			raw := []byte(encode(action))
			if _, err := x.probe(raw); err != nil {
				t.Fatal(err)
			}
			if _, err := x.probe(raw); err == nil {
				t.Fatal("accepted duplicate action")
			}
		}
		if x.decide(x.ctx) != nil {
			t.Fatal("exceeded budget")
		}
	}
	if len(prompts) != 2 || len(prompts[0].Context) != 0 || len(prompts[1].Context) != 1 || len(prompts[1].Previous) != 1 ||
		len(prompts[1].History) != 1 || prompts[1].History[0].Rejected != 1 || prompts[1].History[0].Duplicates != 1 ||
		len(prompts[1].Feedback) != 1 || prompts[1].Feedback[0].Status != "same" || len(prompts[1].Feedback[0].Head) != 1 ||
		strings.Contains(encode(prompts), "-private") || strings.Contains(encode(prompts), "other.py") {
		t.Fatalf("feedback %+v, report %+v", prompts, x.AI)
	}
	if x.AI.StopReason != "changes_confirmed" || x.AI.Status != "complete" || x.Compared != 2 || len(x.Changes) != 1 || !strings.Contains(x.Changes[0].Replay, "--replay") {
		t.Fatalf("%+v %+v", x.AI, x.Report)
	}
}

func TestFXReflection(t *testing.T) { fxReflection(t, "") }
func TestFXNative(t *testing.T) {
	binary := os.Getenv("CI_KIT_TEST_FX")
	if binary == "" {
		t.Skip("set CI_KIT_TEST_FX to a trusted Vercel fx executable")
	}
	if !filepath.IsAbs(binary) {
		t.Fatal("expected absolute fx path")
	}
	fxReflection(t, binary)
}

func TestFXNoFallback(t *testing.T) {
	x := newTestFXBridge(t, func(context.Context, []byte) ([]byte, error) { t.Error("unexpected model request"); return nil, nil }).agent
	x.options.fxPath = filepath.Join(t.TempDir(), "missing")
	x.investigate(x.plan)
	if x.AI.Status != "agent_failed" || !x.incomplete() {
		t.Fatalf("agent failure looked clean %+v", x.AI)
	}
	ctx, cancel := context.WithTimeout(x.ctx, time.Nanosecond)
	cancel()
	x.ctx = ctx
	x.investigate(x.plan)
	if x.AI.Status != "budget" {
		t.Fatal(x.AI)
	}
}
