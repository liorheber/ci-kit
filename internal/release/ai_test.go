package release

import (
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/liorheber/ci-kit/internal/review"
)

type releaseRoundTrip func(*http.Request) *http.Response

func (f releaseRoundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r), nil }

func aiResponse(body string) *http.Response {
	return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}
}

func notesResponse(notes map[string]string, anthropic bool) *http.Response {
	raw, _ := json.Marshal(notes)
	var body map[string]any
	if anthropic {
		body = map[string]any{"stop_reason": "end_turn", "content": []any{map[string]any{"type": "text", "text": string(raw)}}}
	} else {
		body = map[string]any{"choices": []any{map[string]any{"finish_reason": "stop", "message": map[string]string{"content": string(raw)}}}}
	}
	data, _ := json.Marshal(body)
	return aiResponse(string(data))
}

func resetReleaseAI(t *testing.T) {
	t.Helper()
	for _, k := range []string{"OPENAI_API_KEY", "ANTHROPIC_API_KEY", "TYPESAFE_API_KEY", "JEV_API_KEY", "AI_GATEWAY_API_KEY", "GH_TOKEN", "GITHUB_TOKEN", "INPUT_GITHUB_TOKEN"} {
		t.Setenv(k, "")
	}
}

func TestReleaseAIProviderPairs(t *testing.T) {
	const accepted = "Sessions expire after 7 days instead of the previous limit."
	const rejected = "Checkout works on every device."
	changes := []Change{
		{SHA: "secretSHA", Title: "Shorten idle sessions", Kind: "change", PR: 2345, Files: []string{"private-file.go"}, Evidence: []Evidence{{Path: "private-source", Line: 1587, SHA: "secretSHA", Detail: "Session lifetime changed from 30 days to 7 days."}}},
		{SHA: "otherSHA", Title: "Support touch events at checkout", Kind: "feature"},
	}
	for _, pair := range []struct {
		llmHost, llmKey, scoreHost, scoreKey string
	}{
		{"api.openai.com", "OPENAI_API_KEY", "api.typesafe.ai", "TYPESAFE_API_KEY"},
		{"api.anthropic.com", "ANTHROPIC_API_KEY", "api.typesafe.ai", "JEV_API_KEY"},
		{"ai-gateway.vercel.sh", "AI_GATEWAY_API_KEY", "ai-gateway.vercel.sh", "AI_GATEWAY_API_KEY"},
	} {
		t.Run(pair.llmHost, func(t *testing.T) {
			resetReleaseAI(t)
			t.Setenv(pair.llmKey, "fixturekey")
			t.Setenv(pair.scoreKey, "fixturekey")
			var calls int
			client := review.Client(releaseRoundTrip(func(r *http.Request) *http.Response {
				calls++
				data, err := io.ReadAll(r.Body)
				if err != nil {
					t.Fatal(err)
				}
				raw := string(data)
				for _, hidden := range []string{"fixturekey", "secretSHA", "private-file", "private-source", "otherSHA", "2345", "1587", "secret-example"} {
					if strings.Contains(raw, hidden) {
						t.Fatal("unexpected private metadata in request")
					}
				}
				if !strings.Contains(raw, "30 days to 7 days") {
					t.Fatal("missing evidence")
				}
				if calls == 1 {
					if r.URL.Host != pair.llmHost || !strings.Contains(raw, "style sample") || !strings.Contains(raw, "concrete effect") {
						t.Fatal("wrong provider, style or audience")
					}
					return notesResponse(map[string]string{"c0": accepted, "c1": rejected}, pair.llmKey == "ANTHROPIC_API_KEY")
				}
				if calls > 2 || r.URL.Host != pair.scoreHost || strings.Contains(raw, "style sample") || !strings.Contains(raw, accepted) || !strings.Contains(raw, rejected) {
					t.Fatal("expected independent scoring")
				}
				var request struct {
					Questions map[string]any `json:"questions"`
				}
				if err := json.Unmarshal(data, &request); err != nil || len(request.Questions) != 8 {
					t.Fatal("missing or malformed decisions")
				}
				return aiResponse(`{"answers":{
					"c0_visible":{"probability":0.95}, "c0_breaking":{"noul":0.88}, "c0_migration":{"boolean":true}, "c0_supported":{"noul":0.85},
					"c1_visible":{"probability":0.96}, "c1_breaking":{"boolean":false}, "c1_migration":{"boolean":false}, "c1_supported":{"noul":0.84}}}`)
			}))
			a := analyzeWith(review.Options{AI: true}, "customers", changes, []string{"style sample", "token=secret-example"}, client)
			first, second := a.Results["secretSHA"], a.Results["otherSHA"]
			if calls != 2 || len(a.Results) != 2 || first.Note != accepted || *first.Breaking != 0.88 || *first.UserFacing != 0.95 || *first.Migration != 1 || *first.Supported != 0.85 {
				t.Fatalf("incomplete review: %+v", a)
			}
			if second.Note != "" || second.Rejected == "" || *second.Supported != 0.84 || *second.Breaking != 0 || *second.Migration != 0 {
				t.Fatalf("unexpected assessment: %+v", second)
			}
			encoded, _ := json.Marshal(a)
			if strings.Contains(string(encoded), rejected) || changes[0].Note != "" {
				t.Fatal("leaked discarded note or changed source")
			}
		})
	}
}

func TestReleaseAIIsolation(t *testing.T) {
	resetReleaseAI(t)
	t.Setenv("OPENAI_API_KEY", "fixturekey")
	calls := 0
	client := review.Client(releaseRoundTrip(func(r *http.Request) *http.Response {
		calls++
		body, _ := io.ReadAll(r.Body)
		for _, hidden := range []string{"fixturekey", "reverted", "excluded", "overflow", "otp-secret"} {
			if strings.Contains(string(body), hidden) {
				t.Fatalf("leaked %s", hidden)
			}
		}
		return notesResponse(map[string]string{"c0": "Sessions now last 7 days.", "c1": "Switch checkout flags.", "c2": "Unknown row."}, false)
	}))
	changes := []Change{
		{SHA: "a", Title: "Session duration changed to 7 days"},
		{SHA: "b", Title: "Checkout flags added"},
		{SHA: "c", Title: "reverted", RevertedBy: "d"},
		{SHA: "d", Title: "excluded", Excluded: "internal"},
		{SHA: "e", Title: "fixturekey"},
		{SHA: "f", Title: "password=otp-secret"},
		{SHA: "g", Title: strings.Repeat("overflow", 400)},
	}
	if a := analyzeWith(review.Options{}, "developers", changes, nil, client); a != nil || calls != 0 {
		t.Fatal("AI must be opt-in")
	}
	a := analyzeWith(review.Options{AI: true}, "developers", changes, nil, client)
	if calls != 1 || !a.Truncated || a.Omitted != 3 || len(a.Results) > 0 || a.LLM.Error == "" {
		t.Fatalf("mapping or limits failed: %+v", a)
	}
	t.Setenv("OPENAI_API_KEY", "")
	if a := analyzeWith(review.Options{AI: true}, "developers", changes, nil, client); a.Skipped == "" || calls != 1 {
		t.Fatal("missing creds")
	}
	t.Setenv("JEV_API_KEY", "fixturekey")
	if a := analyzeWith(review.Options{AI: true}, "developers", changes[2:], nil, client); a.Skipped == "" || calls != 1 {
		t.Fatal("unsafe batch")
	}
}

func TestReleaseAIProviderFailure(t *testing.T) {
	resetReleaseAI(t)
	t.Setenv("AI_GATEWAY_API_KEY", "fixturekey")
	const note = "Invoices support an additional currency."
	changes := []Change{{SHA: "a", Title: "Add new invoice currency"}}
	for _, tc := range []struct {
		llm, score, wire    string
		wantNote, wantScore bool
	}{
		{"", "off", "", true, false},
		{"off", "", `{"answers":{"c0_visible":{"noul":1},"c0_migration":{"noul":0},"c0_breaking":{"noul":0}}}`, false, true},
		{"", "", "upstream failure echoed private-state", false, false},
		{"", "", `{"answers":{"c0_visible":{"noul":1},"c0_migration":{"noul":0},"c0_breaking":{"noul":0},"c0_supported":{"noul":1.1}}}`, false, false},
	} {
		calls := 0
		client := review.Client(releaseRoundTrip(func(r *http.Request) *http.Response {
			calls++
			if r.URL.Path == "/v1/evaluate" {
				return aiResponse(tc.wire)
			}
			return notesResponse(map[string]string{"c0": note}, false)
		}))
		a := analyzeWith(review.Options{AI: true, LLM: tc.llm, DecisionProvider: tc.score}, "internal", changes, nil, client)
		data, _ := json.Marshal(a)
		rec := a.Results["a"]
		if (rec.Note == note) != tc.wantNote || (rec.Breaking != nil) != tc.wantScore || strings.Contains(string(data), "private-state") || calls > 2 || calls == 0 {
			t.Fatalf("unexpected provider fallback: %s", data)
		}
	}
}

func TestGroundedReleaseNote(t *testing.T) {
	resetReleaseAI(t)
	t.Setenv("GH_TOKEN", "fixturekey")
	row := modelChange{Title: "Shorten login sessions", Details: []string{"Session length changes from 30 days to 7 days."}}
	for _, note := range []string{
		"Login sessions now last 8 days.", "Session length changed from 7 to 30 days.", "Sessions now last 7% longer.",
		"Sleep timer added.", "Checkout changes.", "https://private.invalid/sessions", "Sessions @owner", "Sessions [click](link)",
		"Sessions <script>", "Sessions\n::notice::link", "Sessions\u2028injection", "Sessions \u202ehidden", "Sessions fixturekey",
		"Sessions ::set-output", "Sessions " + strings.Repeat("x", 200), "Sessions #42", "**Sessions**",
	} {
		if groundedNote(note, row) {
			t.Errorf("accepted %q", note)
		}
	}
	if !groundedNote("Login sessions now last 7 days.", row) {
		t.Fatal("rejected grounded suggestion")
	}
	row.Flag = "SESSION_TTL"
	if groundedNote("Login sessions now last 7 days.", row) || !groundedNote("With SESSION_TTL, login sessions last 7 days.", row) {
		t.Fatal("missing rollout condition")
	}
}

func TestReleaseAIReviewLimits(t *testing.T) {
	resetReleaseAI(t)
	t.Setenv("OPENAI_API_KEY", "fixturekey")
	changes := make([]Change, maxAIChanges+1)
	for i := range changes {
		changes[i] = Change{SHA: "change-" + string(rune('a'+i)), Title: "Improve invoice currency display"}
	}
	changes[0].Evidence = []Evidence{{Detail: "first"}, {Detail: "second"}, {Detail: "third"}, {Detail: "fourth"}, {Detail: "hidden-detail"}}
	changes[maxAIChanges].Title = "hidden-title"
	calls := 0
	client := review.Client(releaseRoundTrip(func(req *http.Request) *http.Response {
		calls++
		data, err := io.ReadAll(req.Body)
		if err != nil || strings.Contains(string(data), "hidden-") || !strings.Contains(string(data), "fourth") || !strings.Contains(string(data), "third-style") {
			t.Fatal("unexpected review context")
		}
		notes := map[string]string{}
		for i := range maxAIChanges {
			notes["c"+strconv.Itoa(i)] = "Invoice currency display improved."
		}
		notes["c0"] = "The unrelated library now works."
		return notesResponse(notes, false)
	}))
	a := analyzeWith(review.Options{AI: true, DecisionProvider: "typesafe"}, "developers", changes, []string{"first-style", "second-style", "third-style", "hidden-style"}, client)
	if calls != 1 || !a.Truncated || a.Omitted != 1 || len(a.Results) != maxAIChanges || a.Decision.Error == "" {
		t.Fatalf("incorrect coverage: %+v", a)
	}
	if a.Results[changes[0].SHA].Rejected != "unsafe or ungrounded suggestion" {
		t.Fatal("accepted unrelated claim")
	}
	if x := a.Results[changes[1].SHA]; x.Note != "" || x.Rejected != "verification unavailable" {
		t.Fatal("explicit missing scorer should hold the suggestion")
	}
}

func TestDefaultEvidence(t *testing.T) {
	resetReleaseAI(t)
	row := modelChange{Title: "Revise session lifetime", Details: []string{"session_days changed from 30 to 7"}}
	for _, bad := range []string{"Session lifetime is now 30 days.", "Session lifetime changed from 7 days to 30 days."} {
		if groundedNote(bad, row) {
			t.Errorf("misleading change %q", bad)
		}
	}
	if !groundedNote("Session lifetime dropped from 30 to 7 days.", row) {
		t.Fatal("rejected valid default change")
	}
	row = modelChange{Title: "Retire the previous option", Details: []string{"Removed option --legacy"}}
	if groundedNote("Use --replacement instead of --legacy.", row) {
		t.Fatal("accepted invented option")
	}
	if !groundedNote("The --legacy option was removed.", row) {
		t.Fatal("rejected plain-text option")
	}
}
