package license

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/liorheber/ci-kit/internal/config"
	"github.com/liorheber/ci-kit/internal/jevlint"
)

type mockProvider func(*http.Request) (*http.Response, error)

func (m mockProvider) RoundTrip(req *http.Request) (*http.Response, error) { return m(req) }
func reply(code int, body string) *http.Response {
	return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader(body))}
}
func sample(deps ...Dependency) Inventory {
	return Inventory{Dependencies: deps, Total: len(deps), Manifests: []string{"go.mod"}}
}

func TestJevDecisionAndEvidence(t *testing.T) {
	for _, provider := range []string{"typesafe", "vercel"} {
		t.Run(provider, func(t *testing.T) {
			t.Setenv("TYPESAFE_API_KEY", "fixture")
			t.Setenv("AI_GATEWAY_API_KEY", "fixture")
			t.Setenv("JEV_BASE_URL", "https://invalid.example")
			const terms = "Private use only.\nCredit the creator.\n"
			dep := Dependency{Name: "private/package", Source: "private/LICENSE", Text: terms, Notice: "Not part of the license."}
			policy := config.LicensePolicy{Context: "Selling apps", Requirements: []string{"Permit paid distribution."}, Obligations: map[string]string{"attribution": "warn", "include_license": "allow", "disclose_modifications": "deny"}}
			calls := 0
			opts := Options{AI: true, Provider: provider, MaxRequests: 1, Transport: mockProvider(func(req *http.Request) (*http.Response, error) {
				calls++
				want := "https://api.typesafe.ai/v1/systemone"
				if provider == "vercel" {
					want = "https://ai-gateway.vercel.sh/v1/evaluate"
				}
				if req.URL.String() != want || req.Method != "POST" {
					t.Fatal("unexpected provider destination")
				}
				data, err := io.ReadAll(req.Body)
				if err != nil || strings.Contains(string(data), "private/") || strings.Contains(string(data), dep.Notice) {
					t.Fatal("unexpected provider input")
				}
				var wire struct {
					State     licenseState
					Questions map[string]jevlint.Question
				}
				if err := json.Unmarshal(data, &wire); err != nil || wire.State.Context != policy.Context || len(wire.Questions) != 8 || wire.Questions["check_0"].Type != "choice" {
					t.Fatal(err, wire)
				}
				return reply(200, `{"answers":{
 "check_0":{"type":"choice","choice":"violated","probabilities":{"violated":0.95}},
 "source_0":{"choice":"1","confidence":0.9},
 "check_1":{"choice":"required","confidence":0.80},
 "source_1":{"choice":"2","confidence":0.9},
 "check_2":{"choice":"required","confidence":0.9},
 "check_3":{"choice":"required","confidence":0.99}
 }}`), nil
			})}
			r := evaluate(opts, policy, sample(dep, Dependency{Text: "Different terms"}, dep))
			if r.OK || r.Status != "blocked" || r.Summary.Blocked != 2 || r.Summary.Warnings != 2 || r.Summary.Review != 1 || calls != 1 || r.Decision.Planned != 2 || r.Decision.Reused != 1 || r.Decision.SkipReason != "request_limit" {
				t.Fatalf("%+v", r)
			}
			item := r.Dependencies[0]
			if len(item.Obligations) != 3 || len(item.Reasons) != 2 || item.Checks[0].Evidence != "Private use only.\n" || item.Checks[1].Line != 2 || !strings.Contains(r.Render(false), "Credit the creator.") {
				t.Fatal(item)
			}
		})
	}
}

func TestJevEligibility(t *testing.T) {
	t.Setenv("TYPESAFE_API_KEY", "fixture")
	p := config.LicensePolicy{Allow: []string{"MIT"}, Deny: []string{"Denied"}, Requirements: []string{"Can sell"}}
	o := Options{MaxRequests: 5, AI: true, Transport: mockProvider(func(*http.Request) (*http.Response, error) { t.Fatal("unexpected request"); return nil, nil })}
	r := evaluate(o, p, sample(Dependency{License: "MIT"}, Dependency{License: "Denied", Text: "terms"}, Dependency{Issue: "conflict", Text: "terms"}, Dependency{}, Dependency{Text: "password=fixture"}, Dependency{Text: strings.Repeat("a", 32769)}))
	if r.Summary.Allowed != 1 || r.Summary.Blocked != 1 || r.Summary.Review != 4 || r.Decision.Requests != 0 {
		t.Fatal(r)
	}
	o.AI = false
	r = evaluate(o, p, sample(Dependency{Text: "terms"}, Dependency{License: "MIT", Unverified: true, Text: "modified terms"}))
	if r.Status != "review" || !r.OK || r.Summary.Review != 2 || r.Decision.Planned != 2 || r.Decision.SkipReason != "offline" {
		t.Fatal(r)
	}
	o.AI = true
	t.Setenv("TYPESAFE_API_KEY", "")
	t.Setenv("JEV_API_KEY", "")
	t.Setenv("AI_GATEWAY_API_KEY", "")
	r = evaluate(o, p, sample(Dependency{Text: "terms"}))
	if r.Status != "review" || r.Decision.SkipReason != "missing_api_key" {
		t.Fatal(r)
	}
}

func TestJevUncertainAndFailure(t *testing.T) {
	t.Setenv("TYPESAFE_API_KEY", "fixture")
	for _, tc := range []struct {
		body   string
		status int
		errors int
	}{
		{`{"answers":{}}`, 200, 0},
		{`{"answers":{"check_0":{"choice":"satisfied","confidence":0.79}}}`, 200, 0},
		{`{"answers":{"check_0":{"choice":"satisfied","confidence":1.1}}}`, 200, 0},
		{`{"answers":{"check_0":{"choice":"satisfied"}}}`, 200, 0},
		{`{"answers":{"check_0":{"choice":"response-canary","confidence":1}}}`, 200, 0},
		{`{"answers":{"check_0":{"choice":"uncertain","confidence":0.99}}}`, 200, 0},
		{"response-canary", 500, 1},
		{"invalid", 200, 1},
	} {
		o := Options{AI: true, MaxRequests: 5, Strict: true, Transport: mockProvider(func(req *http.Request) (*http.Response, error) { return reply(tc.status, tc.body), nil })}
		r := evaluate(o, config.LicensePolicy{Requirements: []string{"Can sell"}}, sample(Dependency{Text: "terms"}, Dependency{Text: "more terms"}))
		data, err := json.Marshal(r)
		if err != nil || r.OK || r.Status != "review" || r.Summary.Review != 2 || r.Decision.Errors != tc.errors || strings.Contains(string(data), "response-canary") {
			t.Fatal(r, err)
		}
		if tc.errors > 0 && r.Decision.Requests != 1 {
			t.Fatal("provider error should stop further requests")
		}
	}
}

func TestJevPreapprovalAndExtraQuestions(t *testing.T) {
	t.Setenv("TYPESAFE_API_KEY", "fixture")
	o := Options{AI: true, MaxRequests: 2, Require: []string{"Extra question"}, Transport: mockProvider(func(req *http.Request) (*http.Response, error) {
		data, _ := io.ReadAll(req.Body)
		if !strings.Contains(string(data), "Extra question") {
			t.Fatal("missing extra question")
		}
		if strings.Contains(string(data), "Original question") {
			return reply(200, `{"answers":{"check_0":{"choice":"satisfied","confidence":0.9},"check_1":{"choice":"violated","confidence":0.9}}}`), nil
		}
		return reply(200, `{"answers":{"check_0":{"choice":"satisfied","confidence":0.9}}}`), nil
	})}
	r := evaluate(o, config.LicensePolicy{Allow: []string{"MIT"}, Requirements: []string{"Original question", "Extra question"}}, sample(Dependency{License: "MIT", Text: "terms"}, Dependency{Text: "terms"}))
	if r.Summary.Allowed != 1 || r.Summary.Blocked != 1 || r.Decision.Requests != 2 {
		t.Fatal(r)
	}
}
