package cidoctor

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type modelTransport func(*http.Request) *http.Response

func (f modelTransport) RoundTrip(req *http.Request) (*http.Response, error) { return f(req), nil }

func clearModels(t *testing.T) {
	t.Helper()
	for _, name := range []string{"OPENAI_API_KEY", "ANTHROPIC_API_KEY", "AI_GATEWAY_API_KEY", "JEV_API_KEY", "TYPESAFE_API_KEY"} {
		t.Setenv(name, "")
	}
	t.Setenv("JEV_BASE_URL", "https://untrusted.invalid")
}

func reply(body string) *http.Response {
	return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}
}

func explanation(recommendation string, anthropic bool) *http.Response {
	d, _ := json.Marshal(Diagnosis{Cause: "Registry outage", Recommendation: recommendation, SuggestedFix: "Check registry status", Verification: "Retry the install ::warning::once\nonly"})
	if anthropic {
		return reply(fmt.Sprintf(`{"stop_reason":"end_turn","content":[{"type":"text","text":%q}]}`, d))
	}
	return reply(fmt.Sprintf(`{"choices":[{"finish_reason":"stop","message":{"content":%q}}]}`, d))
}

func TestModelRequests(t *testing.T) {
	for _, tc := range []struct{ key, jevKey, host, jevHost string }{
		{"OPENAI_API_KEY", "TYPESAFE_API_KEY", "api.openai.com", "api.typesafe.ai"},
		{"ANTHROPIC_API_KEY", "JEV_API_KEY", "api.anthropic.com", "api.typesafe.ai"},
		{"AI_GATEWAY_API_KEY", "AI_GATEWAY_API_KEY", "ai-gateway.vercel.sh", "ai-gateway.vercel.sh"},
	} {
		t.Run(tc.host, func(t *testing.T) {
			clearModels(t)
			t.Setenv(tc.key, "llm-key")
			t.Setenv(tc.jevKey, "scorer-key")
			t.Setenv("GH_TOKEN", "github-key")
			path := filepath.Join(t.TempDir(), "ci.log")
			log := "##[group]Run echo error: hidden-script\nError: BAD_ENV\n##[endgroup]\nHTTP 503 Service Unavailable github-key\nexpected password=hidden-password\nregistry.ts:41: failed fetch scorer-key\nnot-for-export"
			if err := os.WriteFile(path, []byte(log), 0600); err != nil {
				t.Fatal(err)
			}
			var calls int
			opt := Options{AI: true, Log: path, Model: "custom/model", JevModel: "custom/jev"}
			opt.transport = modelTransport(func(req *http.Request) *http.Response {
				calls++
				raw, _ := io.ReadAll(req.Body)
				body := string(raw)
				for _, secret := range []string{"hidden-script", "BAD_ENV", "github-key", "scorer-key", "llm-key", "hidden-password", "not-for-export"} {
					if strings.Contains(body, secret) {
						t.Errorf("sent %s to %s", secret, req.URL)
					}
				}
				if req.Method != "POST" || req.URL.Scheme != "https" || !strings.Contains(body, "registry.ts:41") || !strings.Contains(body, "503") {
					t.Error(req.URL, body)
				}
				auth := req.Header.Get("Authorization")
				switch req.URL.Path {
				case "/v1/systemone", "/v1/evaluate":
					if req.URL.Host != tc.jevHost || auth != "Bearer scorer-key" || !strings.Contains(body, "custom/jev") {
						t.Error(req.URL, body)
					}
					if tc.jevHost == "api.typesafe.ai" {
						if !strings.Contains(body, `"type":"noul"`) {
							t.Error(body)
						}
						return reply(`{"answers":{"retry":{"noul":0.94},"fix":{"noul":0.04}}}`)
					}
					if !strings.Contains(body, `"type":"boolean"`) {
						t.Error(body)
					}
					return reply(`{"answers":{"retry":{"probability":0.94},"fix":{"boolean":false}}}`)
				case "/v1/messages":
					if req.URL.Host != tc.host || req.Header.Get("x-api-key") != "llm-key" || req.Header.Get("anthropic-version") != "2023-06-01" || auth != "" || !strings.Contains(body, "output_config") {
						t.Error(req.URL, body)
					}
					return explanation("rerun", true)
				case "/v1/chat/completions":
					if req.URL.Host != tc.host || auth != "Bearer "+os.Getenv(tc.key) || !strings.Contains(body, "response_format") || !strings.Contains(body, "custom/model") {
						t.Error(req.URL, body)
					}
					return explanation("rerun", false)
				default:
					t.Error(req.URL)
					return reply("{}")
				}
			})
			r, err := Run(opt)
			if err != nil || calls != 2 || r.Decision != "rerun" || r.Analysis.Scores.Retry != 0.94 || r.Analysis.Diagnosis == nil {
				t.Fatal(err, calls, r)
			}
			out, _ := json.Marshal(r)
			for _, s := range []string{string(out), r.Render(false), r.Render(true)} {
				if has(s, "github-key", "llm-key", "scorer-key", "registry.ts:41", "::warning::") || !strings.Contains(s, "Registry outage") {
					t.Fatal(s)
				}
			}
			opt.AI, opt.Model, opt.JevModel = false, "", ""
			r, err = Run(opt)
			if err != nil || calls != 2 || r.Analysis != nil {
				t.Fatal("implicit model call", err, calls, r)
			}
		})
	}
}

func TestModelDecisions(t *testing.T) {
	for _, tc := range []struct{ name, decision string }{
		{"no keys", "review"}, {"off", "rerun"}, {"missing selected key", "review"}, {"jev only", "rerun"}, {"llm only", "rerun"},
		{"invalid scores", "review"}, {"contradiction", "review"}, {"invalid JSON", "review"}, {"disagree", "review"},
		{"redirect", "review"}, {"outage", "review"}, {"already retried", "review"}, {"partial", "review"}, {"no evidence", "review"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			clearModels(t)
			r := Report{Attempt: 1, Findings: []Finding{diagnose("HTTP 503 Service Unavailable")}}
			opt := Options{AI: true}
			switch tc.name {
			case "no keys":
			case "off":
				opt.AI = false
				t.Setenv("AI_GATEWAY_API_KEY", "test-key")
			case "missing selected key":
				opt.Jev = "typesafe"
				t.Setenv("OPENAI_API_KEY", "test-key")
			case "invalid scores", "contradiction", "jev only":
				t.Setenv("TYPESAFE_API_KEY", "test-key")
			default:
				t.Setenv("OPENAI_API_KEY", "test-key")
			}
			if tc.name == "already retried" {
				r.Attempt = 2
			}
			if tc.name == "partial" {
				for len(r.Findings) < 7 {
					r.Findings = append(r.Findings, r.Findings[0])
				}
			}
			if tc.name == "no evidence" {
				r.Findings[0] = diagnose("Process completed with exit code 1.")
			}
			calls := 0
			opt.transport = modelTransport(func(req *http.Request) *http.Response {
				calls++
				if calls > 1 || req.URL.Host == "untrusted.invalid" {
					t.Fatal("unexpected request", req.URL)
				}
				switch tc.name {
				case "jev only":
					return reply(`{"answers":{"retry":{"noul":0.8},"fix":{"noul":0.2}}}`)
				case "invalid scores":
					return reply(`{"answers":{"retry":{"noul":7},"fix":{"noul":0}}}`)
				case "contradiction":
					return reply(`{"answers":{"retry":{"noul":0.99},"fix":{"noul":0.91}}}`)
				case "invalid JSON":
					return reply("private response")
				case "disagree":
					return explanation("fix", false)
				case "redirect", "outage":
					res := reply("private response")
					res.StatusCode = 503
					if tc.name == "redirect" {
						res.Header.Set("Location", "https://untrusted.invalid")
						res.StatusCode = 307
					}
					return res
				case "no evidence", "no keys", "off":
					t.Fatal("model call was not expected")
				}
				return explanation("rerun", false)
			})
			r.decide()
			r.assess(opt, nil)
			if r.Decision != tc.decision || strings.Contains(r.Render(true), "private response") {
				t.Fatal(r.Render(true))
			}
		})
	}
}

func TestModelsUseHistoryBeforeApplying(t *testing.T) {
	for _, name := range []string{"past success", "repeated failures", "disagreement"} {
		t.Run(name, func(t *testing.T) {
			clearModels(t)
			t.Setenv("AI_GATEWAY_API_KEY", "fixture-key")
			r, run := historyFixture()
			r.Findings[0].Evidence = "HTTP 503 Service Unavailable"
			first := updateHistory(nil, r, run)[0]
			first.Note = "Wait for service health"
			first.Outcome = "retry_passed"
			if name == "repeated failures" {
				first.Outcome = "retry_failed"
			}
			second := first
			second.Run++
			second.Number++
			book := ledger{Version: 1, Repo: r.Repo, Incidents: []Incident{first, first, second}}
			run.Number += 2
			run.ID += 2
			var writes, calls int
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				switch req.Method + " " + req.URL.Path {
				case "GET /actions/runs/12":
					json.NewEncoder(w).Encode(run)
				case "GET /actions/runs/12/attempts/1/jobs":
					fmt.Fprint(w, `{"total_count":1,"jobs":[{"id":97,"name":"Web","conclusion":"failure","steps":[{"number":1,"name":"Install","conclusion":"failure"}]}]}`)
				case "GET /actions/jobs/97/steps/1/logs":
					fmt.Fprint(w, r.Findings[0].Evidence)
				case "GET /git/ref/heads/ci-doctor-history":
					fmt.Fprint(w, `{"object":{"sha":"history"}}`)
				case "GET /contents/history.json":
					b, _ := json.Marshal(book)
					json.NewEncoder(w).Encode(map[string][]byte{"content": b})
				case "GET /git/ref/heads/topic":
					fmt.Fprintf(w, `{"object":{"sha":%q}}`, run.SHA)
				case "POST /actions/runs/12/rerun-failed-jobs":
					writes++
				default:
					t.Error(req.Method, req.URL)
					http.NotFound(w, req)
				}
			}))
			defer srv.Close()
			c := &client{http: srv.Client(), base: srv.URL, token: "github-fixture"}
			opt := Options{AI: true, Apply: true, History: true, transport: modelTransport(func(req *http.Request) *http.Response {
				calls++
				b, _ := io.ReadAll(req.Body)
				if strings.Count(string(b), first.Note) != 1 || has(string(b), run.SHA, run.Branch, "github-fixture") {
					t.Error(string(b))
				}
				if req.URL.Path == "/v1/evaluate" {
					return reply(`{"answers":{"retry":{"probability":0.96},"fix":{"probability":0.01}}}`)
				}
				if name == "disagreement" {
					return explanation("review", false)
				}
				return explanation("rerun", false)
			})}
			got, err := c.investigate(r.Repo, run.ID, opt)
			if err != nil || calls != 2 {
				t.Fatal(err, got)
			}
			if name == "past success" {
				if writes != 1 || got.Action != "rerun_requested" || got.Memory.Outcomes.RetryPassed != 2 {
					t.Fatal(writes, got)
				}
			} else if writes != 0 || got.Decision != "review" || got.Action != "none" {
				t.Fatal(writes, got)
			}
		})
	}
}

func TestUnknownFailureGetsAdviceWithoutAuthorizingRetry(t *testing.T) {
	clearModels(t)
	t.Setenv("ANTHROPIC_API_KEY", "fixture-key")
	r := Report{Findings: []Finding{inspectLog("TypeError: invoice.map is not a function\nProcess completed with exit code 1.", true)}}
	r.decide()
	opt := Options{AI: true, transport: modelTransport(func(req *http.Request) *http.Response {
		b, _ := io.ReadAll(req.Body)
		if !strings.Contains(string(b), "invoice.map") {
			t.Error("missing exception")
		}
		return explanation("rerun", true)
	})}
	r.assess(opt, nil)
	if r.Decision != "review" || r.Analysis.Diagnosis == nil {
		t.Fatal(r)
	}
}
