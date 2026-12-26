package jevlint

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/liorheber/ci-kit/internal/config"
	"github.com/liorheber/ci-kit/internal/diffparse"
	"github.com/liorheber/ci-kit/internal/gitx"
)

const (
	MaxQuestionsPerRequest = 64
	DefaultBaseURL         = "https://api.typesafe.ai"
	DefaultModel           = "jev-latest"
	maxStateChars          = 80000
)

type Question struct {
	Type         string      `json:"type"`
	Instructions string      `json:"instructions"`
	Criteria     interface{} `json:"criteria,omitempty"`
}

type Request struct {
	Model     string              `json:"model"`
	State     PullRequestState    `json:"state"`
	Questions map[string]Question `json:"questions"`
}

type Answer struct {
	Type          string             `json:"type"`
	Noul          *float64           `json:"noul,omitempty"`
	Choice        string             `json:"choice,omitempty"`
	Score         *float64           `json:"score,omitempty"`
	Confidence    *float64           `json:"confidence,omitempty"`
	Probabilities map[string]float64 `json:"probabilities,omitempty"`
}

type Response struct {
	Model   string            `json:"model"`
	Answers map[string]Answer `json:"answers"`
}

type PullRequestState struct {
	Kind  string `json:"kind"`
	Files []struct {
		Path   string `json:"path"`
		Status string `json:"status"`
	} `json:"files"`
	Hunks []struct {
		Path    string   `json:"path"`
		Added   []string `json:"added"`
		Removed []string `json:"removed"`
	} `json:"hunks"`
	Truncated bool `json:"truncated"`
}

type EvalResult struct {
	Findings []Finding `json:"findings"`
	Skipped  bool      `json:"skipped"`
	Requests int       `json:"requests"`
	Model    string    `json:"model,omitempty"`
}

type HTTPDoer interface {
	Do(req *http.Request) (*http.Response, error)
}

func SystemOneURL(baseURL string) string {
	trimmed := strings.TrimRight(baseURL, "/")
	if strings.HasSuffix(trimmed, "/v1/systemone") {
		return trimmed
	}
	if strings.HasSuffix(trimmed, "/v1") {
		return trimmed + "/systemone"
	}
	return trimmed + "/v1/systemone"
}

func BuildState(files []gitx.ChangedFile, diffs []diffparse.FileDiff) PullRequestState {
	state := PullRequestState{Kind: "pull_request_diff"}
	for _, f := range files {
		state.Files = append(state.Files, struct {
			Path   string `json:"path"`
			Status string `json:"status"`
		}{Path: f.Path, Status: string(f.Status)})
	}
	for _, d := range diffs {
		h := struct {
			Path    string   `json:"path"`
			Added   []string `json:"added"`
			Removed []string `json:"removed"`
		}{Path: d.Path}
		for _, hunk := range d.Hunks {
			for _, line := range hunk.Lines {
				switch line.Kind {
				case diffparse.KindAdd:
					h.Added = append(h.Added, line.Text)
				case diffparse.KindDel:
					h.Removed = append(h.Removed, line.Text)
				}
			}
		}
		state.Hunks = append(state.Hunks, h)
	}
	encoded, _ := json.Marshal(state)
	for len(encoded) > maxStateChars && len(state.Hunks) > 0 {
		last := &state.Hunks[len(state.Hunks)-1]
		if len(last.Added)+len(last.Removed) > 8 {
			if len(last.Added) > 1 {
				last.Added = last.Added[:max(1, len(last.Added)/2)]
			}
			if len(last.Removed) > 1 {
				last.Removed = last.Removed[:max(1, len(last.Removed)/2)]
			}
		} else {
			state.Hunks = state.Hunks[:len(state.Hunks)-1]
		}
		state.Truncated = true
		encoded, _ = json.Marshal(state)
	}
	return state
}

func Evaluate(cfg config.JevConfig, state PullRequestState, apiKey, baseURL, model string, client HTTPDoer) (EvalResult, error) {
	apiKey = strings.TrimSpace(apiKey)
	if apiKey == "" || len(cfg.Rules) == 0 {
		return EvalResult{Skipped: true}, nil
	}
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}
	if baseURL == "" {
		baseURL = cfg.BaseURL
	}
	if baseURL == "" {
		baseURL = DefaultBaseURL
	}
	if model == "" {
		model = cfg.Model
	}
	if model == "" {
		model = DefaultModel
	}
	url := SystemOneURL(baseURL)
	var findings []Finding
	requests := 0
	answeredModel := ""
	for _, chunk := range chunkRules(cfg.Rules, MaxQuestionsPerRequest) {
		questions := map[string]Question{}
		for _, rule := range chunk {
			questions[rule.ID] = toQuestion(rule)
		}
		body, err := json.Marshal(Request{Model: model, State: state, Questions: questions})
		if err != nil {
			return EvalResult{}, err
		}
		req, err := http.NewRequest(http.MethodPost, url, bytes.NewReader(body))
		if err != nil {
			return EvalResult{}, err
		}
		req.Header.Set("Authorization", "Bearer "+apiKey)
		req.Header.Set("Content-Type", "application/json")
		resp, err := client.Do(req)
		if err != nil {
			return EvalResult{}, err
		}
		raw, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		requests++
		if resp.StatusCode >= 300 {
			return EvalResult{}, fmt.Errorf("Jev request failed (%d): %s", resp.StatusCode, truncate(string(raw), 400))
		}
		var payload Response
		if err := json.Unmarshal(raw, &payload); err != nil {
			return EvalResult{}, fmt.Errorf("Jev response: %w", err)
		}
		if payload.Answers == nil {
			return EvalResult{}, fmt.Errorf("Jev response did not include an answers object")
		}
		answeredModel = payload.Model
		findings = append(findings, findingsFromAnswers(chunk, payload.Answers)...)
	}
	return EvalResult{Findings: findings, Requests: requests, Model: answeredModel}, nil
}

func toQuestion(rule config.JevRule) Question {
	q := Question{Type: rule.Type, Instructions: rule.Instructions, Criteria: rule.Criteria}
	return q
}

func chunkRules(rules []config.JevRule, size int) [][]config.JevRule {
	var chunks [][]config.JevRule
	for i := 0; i < len(rules); i += size {
		end := i + size
		if end > len(rules) {
			end = len(rules)
		}
		chunks = append(chunks, rules[i:end])
	}
	return chunks
}

func gate(value, fail, warn float64) string {
	if value >= fail {
		return "error"
	}
	if value >= warn {
		return "warning"
	}
	return ""
}

func findingsFromAnswers(rules []config.JevRule, answers map[string]Answer) []Finding {
	var findings []Finding
	for _, rule := range rules {
		answer, ok := answers[rule.ID]
		if !ok {
			findings = append(findings, Finding{RuleID: rule.ID, Severity: "error", Message: "Jev returned no answer for " + rule.ID})
			continue
		}
		switch rule.Type {
		case "noul":
			if (answer.Type != "" && answer.Type != "noul") || answer.Noul == nil {
				findings = append(findings, Finding{RuleID: rule.ID, Severity: "error", Message: "Jev answer for " + rule.ID + " was not a noul"})
				continue
			}
			sev := gate(*answer.Noul, rule.FailThreshold, rule.WarnThreshold)
			if sev == "" {
				continue
			}
			findings = append(findings, Finding{
				RuleID: rule.ID, Severity: sev,
				Message: fmt.Sprintf("%s (noul %.3f)", rule.Message, *answer.Noul),
			})
		case "choice":
			if answer.Choice == "" || answer.Confidence == nil {
				findings = append(findings, Finding{RuleID: rule.ID, Severity: "error", Message: "Jev answer for " + rule.ID + " was not a choice"})
				continue
			}
			if !contains(rule.FailChoices, answer.Choice) {
				continue
			}
			sev := gate(*answer.Confidence, rule.FailThreshold, rule.WarnThreshold)
			if sev == "" {
				continue
			}
			findings = append(findings, Finding{
				RuleID: rule.ID, Severity: sev,
				Message: fmt.Sprintf("%s (choice %s, confidence %.3f)", rule.Message, answer.Choice, *answer.Confidence),
			})
		default:
			if answer.Score == nil || answer.Confidence == nil {
				findings = append(findings, Finding{RuleID: rule.ID, Severity: "error", Message: "Jev answer for " + rule.ID + " was not a score"})
				continue
			}
			if rule.FailScore == nil || *answer.Score < *rule.FailScore {
				continue
			}
			sev := gate(*answer.Confidence, rule.FailThreshold, rule.WarnThreshold)
			if sev == "" {
				continue
			}
			findings = append(findings, Finding{
				RuleID: rule.ID, Severity: sev,
				Message: fmt.Sprintf("%s (score %.3f, confidence %.3f)", rule.Message, *answer.Score, *answer.Confidence),
			})
		}
	}
	return findings
}

func contains(items []string, want string) bool {
	for _, item := range items {
		if item == want {
			return true
		}
	}
	return false
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}

func max(a, b int) int {
	if a > b {
		return a
	}
	return b
}
