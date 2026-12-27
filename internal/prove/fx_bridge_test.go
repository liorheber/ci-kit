package prove

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func newTestFXBridge(t *testing.T, planner inputModel) *fxBridge {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	t.Cleanup(cancel)
	const path = "calc.py"
	plan := prepareAI([]aiExcerpt{{Path: path, Head: []string{"def count(n):"}}})
	plan.register(Target{Path: path, Name: "count"}, 0)
	plan.callers = map[string]aiExcerpt{path: {Path: path, Base: []string{"return count(2)"}}}
	report := &Report{AI: &AIReport{Status: "complete"}, Coverage: []Coverage{{Path: path, Function: "count"}}}
	run := &comparison{ctx: ctx, Report: report, options: Options{planner: planner, Agent: "fx", AIRounds: 2, MaxInputs: 10}}
	return &fxBridge{agent: &investigation{comparison: run, plan: plan}}
}

func testFXChat(b *fxBridge, body string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPost, "/model/chat/completions", strings.NewReader(body))
	b.chat(b.agent.ctx, w, r)
	return w
}

const testFXInitial = `{"model":"planner","stream":true,"messages":[{"role":"system","content":"private-local-message"},{"role":"user","content":"` + fxTask + `"}]}`

// Read the stream as a client would. Never accept a tool name or arbitrary
// output from the provider as an executable operation.
func testFXDelta(t *testing.T, response *httptest.ResponseRecorder, reason string) string {
	t.Helper()
	if response.Code != http.StatusOK || response.Header().Get("Content-Type") != "text/event-stream" || response.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("unexpected stream %d %v", response.Code, response.Header())
	}
	pieces := strings.Split(response.Body.String(), "\n\n")
	if len(pieces) != 4 || pieces[2] != "data: [DONE]" || pieces[3] != "" {
		t.Fatal(response.Body.String())
	}
	var result string
	for i, line := range pieces[:2] {
		var chunk struct {
			Object  string
			Choices []struct {
				Delta  json.RawMessage
				Finish *string `json:"finish_reason"`
			}
		}
		payload, ok := strings.CutPrefix(line, "data: ")
		if !ok || json.Unmarshal([]byte(payload), &chunk) != nil || chunk.Object != "chat.completion.chunk" || len(chunk.Choices) != 1 {
			t.Fatal(line)
		}
		c := chunk.Choices[0]
		if i == 0 {
			if c.Finish != nil {
				t.Fatal(line)
			}
			result = string(c.Delta)
		} else if c.Finish == nil || *c.Finish != reason || string(c.Delta) != "{}" {
			t.Fatal(line)
		}
	}
	return result
}

func TestFXBridgeInspectThenStop(t *testing.T) {
	var requests []fxRequest
	b := newTestFXBridge(t, func(ctx context.Context, body []byte) ([]byte, error) {
		var request fxRequest
		if json.Unmarshal(body, &request) != nil || strings.Contains(string(body), "private-local-message") {
			t.Fatalf("unfiltered model request %s", body)
		}
		requests = append(requests, request)
		if len(requests) == 1 {
			return []byte(`{"strategy":"inspect","inspect":true,"calls":[]}`), nil
		}
		return []byte(`{"strategy":"stop","inspect":false,"calls":[]}`), nil
	})
	delta := testFXDelta(t, testFXChat(b, testFXInitial), "tool_calls")
	var msg struct {
		Calls []struct {
			ID, Type string
			Function struct{ Name, Arguments string }
		} `json:"tool_calls"`
	}
	if json.Unmarshal([]byte(delta), &msg) != nil || len(msg.Calls) != 1 {
		t.Fatal(delta)
	}
	c := msg.Calls[0]
	var wrapper struct {
		Run       string
		Arguments json.RawMessage
	}
	if c.ID != "probe1" || c.Type != "function" || c.Function.Name != "toolbox" || json.Unmarshal([]byte(c.Function.Arguments), &wrapper) != nil || wrapper.Run != "mcp_prove_probe" || string(wrapper.Arguments) != encode(b.agent.pending) {
		t.Fatal(delta)
	}
	if testFXChat(b, testFXInitial).Code != 400 || len(requests) != 1 {
		t.Fatal("asked for a new decision before receiving evidence")
	}
	mcp := fxMCP(b.agent.ctx, b.agent.probe)
	rpc := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"probe","arguments":` + string(wrapper.Arguments) + `}}`
	modified := strings.Replace(rpc, `"inspect":true`, `"inspect":false`, 1)
	if w := fxMCPPost(mcp, modified); !strings.Contains(w.Body.String(), `"isError":true`) || b.agent.pending == nil || len(b.agent.history) != 0 {
		t.Fatal("altered invocation consumed a pending decision")
	}
	var reply struct{ Result json.RawMessage }
	if json.Unmarshal(fxMCPPost(mcp, rpc).Body.Bytes(), &reply) != nil || len(b.agent.history) != 1 || b.agent.pending != nil {
		t.Fatal("missing comparison observation")
	}
	if w := fxMCPPost(mcp, rpc); !strings.Contains(w.Body.String(), `"isError":true`) || len(b.agent.history) != 1 {
		t.Fatal("duplicate invocation reused a consumed decision")
	}
	observation := `{"server":"prove","tool":"mcp_prove_probe","result":` + string(reply.Result) + `}`
	message := `{"model":"planner","stream":true,"messages":[{"role":"tool","tool_call_id":"probe1","content":` + encode(observation) + `}]}`
	for _, bad := range []string{
		testFXInitial,
		strings.Replace(message, "probe1", "probe2", 1),
		strings.Replace(message, `\"server\":`, `\"server\":\"untrusted\",\"server\":`, 1),
		strings.Replace(message, "mcp_prove_probe", "another", 1),
		strings.Replace(message, "inspected_files", "private-local-message", 1),
		strings.Replace(message, `"role":"tool"`, `"role":"user"`, 1),
		strings.Replace(message, `\"content\":`, `\"isError\":true,\"content\":`, 1),
	} {
		if testFXChat(b, bad).Code != 400 || len(requests) != 1 {
			t.Fatal("accepted mismatched observation", bad)
		}
	}
	last := testFXDelta(t, testFXChat(b, message), "stop")
	if last != `{"content":"done","role":"assistant"}` || !b.finished || b.agent.AI.StopReason != "agent_stopped" {
		t.Fatal(last, b.agent.AI)
	}
	if len(requests) != 2 || len(requests[0].Context) != 0 || len(requests[1].Context) != 1 || len(requests[1].History) != 1 || requests[1].History[0].Inspected != 1 || requests[1].Remaining != 1 {
		t.Fatal(encode(requests))
	}
	if testFXChat(b, message).Code != 400 || len(requests) != 2 {
		t.Fatal("reopened finished session")
	}
}

func TestFXBridgeRejectsInvalidPrompts(t *testing.T) {
	b := newTestFXBridge(t, func(context.Context, []byte) ([]byte, error) { t.Fatal("unexpected provider call"); return nil, nil })
	for _, bad := range []string{"", "{}", testFXInitial + "{}", strings.Repeat(" ", 1<<20) + testFXInitial,
		strings.Replace(testFXInitial, "planner", "other", 1),
		strings.Replace(testFXInitial, "{", `{"model":"other",`, 1),
		strings.Replace(testFXInitial, "true", "false", 1),
		strings.Replace(testFXInitial, fxTask, "unexpected", 1),
		strings.Replace(testFXInitial, `"role":"user"`, `"role":"tool"`, 1),
	} {
		if w := testFXChat(b, bad); w.Code != 400 || w.Body.Len() != 0 {
			t.Fatal(w.Code, w.Body.String())
		}
	}
}

func TestFXBridgeProviderFailures(t *testing.T) {
	for _, tc := range []struct {
		want, body string
		err        error
	}{
		{"provider_failed", "private-output", errors.New("private-error")},
		{"invalid_action", `{"strategy":"private-output","inspect":false,"calls":[]}`, nil},
		{"invalid_input", `{"strategy":"boundary","inspect":false,"calls":["private-output"]}`, nil},
	} {
		b := newTestFXBridge(t, func(context.Context, []byte) ([]byte, error) { return []byte(tc.body), tc.err })
		w := testFXChat(b, testFXInitial)
		testFXDelta(t, w, "stop")
		if !b.finished || b.agent.AI.Status != tc.want || b.agent.pending != nil || strings.Contains(w.Body.String()+encode(b.agent.AI), "private-") {
			t.Fatal(w.Body.String(), encode(b.agent.AI))
		}
	}
}

func TestFXBridgeProfile(t *testing.T) {
	root := t.TempDir()
	work, home := filepath.Join(root, "work"), filepath.Join(root, "home")
	const base = "http://127.0.0.1:54321/test-session"
	if err := fxProfile(work, home, base, 3); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{}
	for _, name := range []string{"settings.json", "mcp.json"} {
		path := filepath.Join(home, name)
		b, err := os.ReadFile(path)
		if err != nil || !json.Valid(b) {
			t.Fatal(name, err)
		}
		files[name] = string(b)
		if runtime.GOOS != "windows" {
			info, err := os.Stat(path)
			if err != nil || info.Mode().Perm()&0077 != 0 {
				t.Fatal("profile is not private", name)
			}
		}
	}
	var settings struct {
		Provider    string
		Steps       int               `json:"max_agent_steps"`
		Permissions map[string]string `json:"permission"`
		Providers   map[string]struct {
			URL  string `json:"base_url"`
			Auth map[string]string
		}
	}
	if json.Unmarshal([]byte(files["settings.json"]), &settings) != nil || settings.Provider != "local" || settings.Steps != 5 || len(settings.Providers) != 1 ||
		settings.Providers["local"].URL != base+"/model" || settings.Providers["local"].Auth["type"] != "none" ||
		len(settings.Permissions) != 3 || settings.Permissions["*"] != "deny" || settings.Permissions["toolbox"] != "allow" || settings.Permissions[fxTool] != "allow" {
		t.Fatal("unexpected model, permissions or step budget")
	}
	var mcp struct{ MCPServers map[string]map[string]string }
	if json.Unmarshal([]byte(files["mcp.json"]), &mcp) != nil || len(mcp.MCPServers) != 1 || mcp.MCPServers["prove"]["url"] != base+"/mcp" || len(mcp.MCPServers["prove"]) != 2 {
		t.Fatal("unexpected tool connection")
	}
	if fxProfile(work, home, base, 3) == nil {
		t.Fatal("reused an existing profile")
	}
}

func TestFXBridgeSessionResult(t *testing.T) {
	const ok = `{"exit_code":0,"final_output":"done","tool_calls":[{"name":"mcp_prove_probe","status":"success"}]}`
	if err := validateFXResult([]byte(ok), 1); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{ok + "{}", strings.Replace(ok, `"exit_code":0,`, "", 1),
		strings.Replace(ok, `"exit_code":0`, `"exit_code":1`, 1),
		strings.Replace(ok, "done", "other", 1),
		strings.Replace(ok, "{", `{"exit_code":1,`, 1),
		strings.Replace(ok, "mcp_prove_probe", "shell", 1),
		strings.Replace(ok, "success", "failed", 1),
		strings.Replace(ok, "{", `{"partial":true,`, 1),
		strings.Replace(ok, "{", `{"subagents":[{}],`, 1),
	} {
		if validateFXResult([]byte(bad), 1) == nil {
			t.Fatalf("accepted incomplete session %s", bad)
		}
	}
	if validateFXResult([]byte(ok), 0) == nil {
		t.Fatal("accepted an unreported probe")
	}
}

func TestFXBridgePrivateEndpoint(t *testing.T) {
	const host = "127.0.0.1:12345"
	const prefix = "/temporary-session"
	const base = "http://" + host
	for _, suffix := range []string{"/mcp", "/model/chat/completions"} {
		url := base + prefix + suffix
		if !fxAllowed(httptest.NewRequest("POST", url, nil), host, prefix) {
			t.Fatal("blocked internal endpoint", suffix)
		}
		for _, tc := range []struct{ method, target string }{
			{"GET", url},
			{"OPTIONS", url},
			{"POST", url + "?"},
			{"POST", url + "?extra=1"},
			{"POST", url + "/"},
			{"POST", base + suffix},
			{"POST", base + prefix + "2" + suffix},
			{"POST", base + prefix + "/." + suffix},
			{"POST", base + prefix + "%2F" + suffix[1:]},
			{"POST", base + "/%74emporary-session" + suffix},
			{"POST", "http://localhost:12345" + prefix + suffix},
			{"POST", "http://127.0.0.1:12346" + prefix + suffix},
		} {
			if fxAllowed(httptest.NewRequest(tc.method, tc.target, nil), host, prefix) {
				t.Fatal("accepted invalid route", tc)
			}
		}
		for _, origin := range []string{"", "null", base, "https://example.invalid"} {
			req := httptest.NewRequest(http.MethodPost, url, nil)
			req.Header.Set("Origin", origin)
			if fxAllowed(req, host, prefix) {
				t.Fatal("accepted origin header", origin)
			}
		}
	}
}

func TestFXBridgeCancelDuringSelection(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	b := newTestFXBridge(t, func(inner context.Context, _ []byte) ([]byte, error) {
		cancel()
		if inner.Err() == nil {
			t.Fatal("selection did not observe cancellation")
		}
		return []byte(`{"strategy":"inspect","calls":[],"inspect":true}`), nil
	})
	w := httptest.NewRecorder()
	b.chat(ctx, w, httptest.NewRequest(http.MethodPost, "/", strings.NewReader(testFXInitial)))
	testFXDelta(t, w, "stop")
	if b.agent.AI.Status != "selection_timeout" || b.agent.pending != nil || !b.finished {
		t.Fatal("late action reached the tool")
	}
}

func TestFXCorrectsUnusableActionsWithinRoundLimit(t *testing.T) {
	const valid = `{"strategy":"boundary","inspect":false,"calls":["{\"path\":\"calc.py\",\"function\":\"count\",\"args\":[1]}"]}`
	for _, tc := range []struct{ body, reason string }{
		{`{"strategy":"private-data"}`, "invalid_action"},
		{`{"strategy":"boundary","inspect":false,"calls":["private-data"]}`, "invalid_input"},
		{`{"strategy":"stop","inspect":false,"calls":[]}`, "no_comparison"},
	} {
		n := 0
		b := newTestFXBridge(t, func(ctx context.Context, data []byte) ([]byte, error) {
			n++
			var q fxRequest
			if json.Unmarshal(data, &q) != nil || q.Round != n || q.Remaining != 3-n || len(q.History) != 0 || strings.Contains(string(data), "private-data") {
				t.Fatalf("invalid request %s", data)
			}
			if n == 1 {
				return []byte(tc.body), nil
			}
			if n != 2 || q.Repair != tc.reason {
				t.Fatalf("unexpected repair %q", q.Repair)
			}
			return []byte(valid), nil
		})
		delta := testFXDelta(t, testFXChat(b, testFXInitial), "tool_calls")
		a := b.agent.AI
		if n != 2 || len(a.Rounds) != 2 || a.Rounds[0].Issue != tc.reason || a.Rounds[0].Compared != 0 || b.agent.pending == nil || !strings.Contains(delta, "probe1") || strings.Contains(delta+encode(a), "private-data") {
			t.Fatalf("unverified correction %+v %s", a, delta)
		}
		b.agent.pending = nil
		if b.agent.decide(b.agent.ctx) != nil || a.StopReason != "round_limit" || n != 2 {
			t.Fatal("correction exceeded round limit")
		}
	}
}

func TestFXDoesNotRetryProviderFailure(t *testing.T) {
	n := 0
	b := newTestFXBridge(t, func(context.Context, []byte) ([]byte, error) { n++; return nil, errors.New("private") })
	testFXDelta(t, testFXChat(b, testFXInitial), "stop")
	if n != 1 || len(b.agent.AI.Rounds) != 1 || b.agent.AI.Status != "provider_failed" {
		t.Fatal("provider error should be terminal")
	}
}
