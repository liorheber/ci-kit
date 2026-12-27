package review

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
)

type fakeTransport func(*http.Request) *http.Response

func (f fakeTransport) RoundTrip(req *http.Request) (*http.Response, error) { return f(req), nil }

func TestReviewBoundaries(t *testing.T) {
	for _, env := range []string{"OPENAI_API_KEY", "ANTHROPIC_API_KEY", "JEV_API_KEY", "TYPESAFE_API_KEY", "AI_GATEWAY_API_KEY"} {
		t.Setenv(env, "")
	}
	for _, cmd := range []string{"pr-brief", "visual-diff"} {
		t.Run(cmd, func(t *testing.T) {
			calls := 0
			var broken bool
			opt := Options{transport: fakeTransport(func(req *http.Request) *http.Response {
				calls++
				raw, _ := io.ReadAll(req.Body)
				if req.URL.Host != "ai-gateway.vercel.sh" || req.Header.Get("Authorization") != "Bearer fixture-secret" || strings.Contains(string(raw), "fixture-secret") || !strings.Contains(string(raw), "marker") {
					t.Fatal("wrong provider or evidence")
				}
				resp := &http.Response{StatusCode: 200, Header: http.Header{}}
				switch req.URL.Path {
				case "/v1/evaluate":
					resp.Body = io.NopCloser(strings.NewReader(`{"answers":{"inspect":{"probability":0.81}}}`))
				case "/v1/chat/completions":
					if strings.Contains(string(raw), `"reasoning":{"effort":"low"}`) != (cmd == "pr-brief") {
						t.Fatal("unexpected reasoning setting")
					}
					if strings.Contains(string(raw), `"target":{"type":"integer"}`) != (cmd == "pr-brief") {
						t.Fatal("wrong response schema")
					}
					payload := `{"focus":"Inspect target 1","rationale":"Changed evidence","verification":"Check ` + "`" + " manually\\n::notice::once\"}"
					if cmd == "pr-brief" {
						payload = `{"target":1,` + payload[1:]
					}
					resp.Body = io.NopCloser(strings.NewReader(fmt.Sprintf(`{"choices":[{"finish_reason":"stop","message":{"content":%q}}]}`, payload)))
				default:
					t.Fatal(req.URL)
				}
				if broken {
					resp.StatusCode = 307
					resp.Header.Set("Location", "https://example.invalid")
					resp.Body = io.NopCloser(strings.NewReader("provider body"))
				}
				return resp
			})}
			data := map[string]int{"marker": 1}
			if a := Analyze(opt, cmd, data); a != nil || a.Render(true) != "" {
				t.Fatal(a)
			}
			opt.AI = true
			if a := Analyze(opt, cmd, data); a.Skipped == "" {
				t.Fatal(a)
			}
			if cmd == "pr-brief" {
				opt.Model = "amazon/ergo-1.0"
			}
			t.Setenv("AI_GATEWAY_API_KEY", "fixture-secret")
			for _, bad := range []string{"fixture-secret", "token=bad", "https://example.invalid", strings.Repeat("a", 24001)} {
				if a := Analyze(opt, cmd, bad); a.Skipped == "" || calls != 0 {
					t.Fatal("unsafe evidence sent")
				}
			}
			a := Analyze(opt, cmd, data)
			if a.Advice == nil || a.Score == nil || *a.Score != .81 || calls != 2 {
				t.Fatal(a.Render(true), calls)
			}
			if (cmd == "pr-brief") != (a.Advice.Target == 1) {
				t.Fatal("wrong focus target")
			}
			encoded, _ := json.Marshal(a)
			for _, out := range []string{string(encoded), a.Render(true), a.Render(false)} {
				if strings.Contains(out, "fixture-secret") || strings.Contains(out, "::notice") || !strings.Contains(out, "Inspect target") {
					t.Error(out)
				}
			}
			broken = true
			a = Analyze(opt, cmd, data)
			if calls != 4 || a.Advice != nil || a.Score != nil || strings.Contains(a.Render(true), "provider body") {
				t.Fatal("redirect or leakage", calls)
			}
		})
	}
}
