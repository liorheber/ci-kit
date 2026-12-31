package jevlint

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/liorheber/ci-kit/internal/config"
	"github.com/liorheber/ci-kit/internal/diffparse"
	"github.com/liorheber/ci-kit/internal/gitx"
)

const (
	MaxQuestionsPerRequest = 64
	DefaultBaseURL         = DefaultTypeSafeURL
	DefaultModel           = DefaultTypeSafeModel
	maxStateChars          = 80000
	maxResponseBytes       = 1 << 20
	maxRetryAttempts       = 3
	retryBaseDelay         = 200 * time.Millisecond
	retryMaxDelay          = 5 * time.Second
)

var errRedirectNotAllowed = errors.New("Jev API redirects are not allowed")

type Question struct {
	Type         string      `json:"type"`
	Instructions string      `json:"instructions"`
	Criteria     interface{} `json:"criteria,omitempty"`
}

type Request = evaluationRequest[PullRequestState]

type evaluationRequest[T any] struct {
	Model           string              `json:"model"`
	State           T                   `json:"state"`
	Questions       map[string]Question `json:"questions"`
	ProviderOptions *providerOptions    `json:"providerOptions,omitempty"`
}

type providerOptions struct {
	Gateway gatewayOptions `json:"gateway"`
}

type gatewayOptions struct {
	ZeroDataRetention bool `json:"zeroDataRetention"`
}

type Answer struct {
	Type          string             `json:"type"`
	Noul          *float64           `json:"noul,omitempty"`
	Probability   *float64           `json:"probability,omitempty"`
	Boolean       *bool              `json:"boolean,omitempty"`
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

type QuestionScore struct {
	Key         string  `json:"key"`
	Question    string  `json:"question"`
	Weight      float64 `json:"weight"`
	Probability float64 `json:"probability"`
	Invert      bool    `json:"invert,omitempty"`
	Value       float64 `json:"value"`
}

type RuleEval struct {
	RuleID    string          `json:"rule_id"`
	Score     float64         `json:"score"`
	Severity  string          `json:"severity,omitempty"`
	Questions []QuestionScore `json:"questions,omitempty"`
}

type EvalResult struct {
	Findings   []Finding  `json:"findings"`
	Results    []RuleEval `json:"results,omitempty"`
	Skipped    bool       `json:"skipped"`
	SkipReason string     `json:"skip_reason,omitempty"`
	Truncated  bool       `json:"truncated,omitempty"`
	Requests   int        `json:"requests"`
	Model      string     `json:"model,omitempty"`
	Provider   string     `json:"provider,omitempty"`
	Wire       string     `json:"wire,omitempty"`
}

type HTTPDoer interface {
	Do(req *http.Request) (*http.Response, error)
}

type pendingQuestion struct {
	Key      string
	Rule     config.JevRule
	Index    int
	Question config.JevQuestion
	Single   bool
}

func SystemOneURL(baseURL string) string {
	trimmed := strings.TrimRight(baseURL, "/")
	if strings.HasSuffix(trimmed, "/v1/systemone") {
		return trimmed
	}
	if strings.HasSuffix(trimmed, "/v1") {
		return trimmed + "/systemone"
	}
	if strings.HasSuffix(trimmed, "/typesafe") {
		return trimmed + "/v1/systemone"
	}
	return trimmed + "/v1/systemone"
}

type stateHunk = struct {
	Path    string   `json:"path"`
	Added   []string `json:"added"`
	Removed []string `json:"removed"`
}

func jsonEncodedLen(buf *bytes.Buffer, enc *json.Encoder, v any) int {
	buf.Reset()
	_ = enc.Encode(v)
	if buf.Len() == 0 {
		return 0
	}
	return buf.Len() - 1 // json.Encoder.Encode appends a trailing newline
}

func trimHunkToBudget(h stateHunk, budget int, buf *bytes.Buffer, enc *json.Encoder) (stateHunk, bool) {
	trimmed := stateHunk{Path: h.Path}
	used := jsonEncodedLen(buf, enc, trimmed)
	if used > budget {
		return stateHunk{}, false
	}

	hadLines := len(h.Added) > 0 || len(h.Removed) > 0
	ai, ri := 0, 0
	addedDone := len(h.Added) == 0
	removedDone := len(h.Removed) == 0

	appendLine := func(dst *[]string, line string) bool {
		lineLen := jsonEncodedLen(buf, enc, line)
		delta := 1 + lineLen // comma + serialized string
		if len(*dst) == 0 {
			delta = lineLen - 2 // "null" (4) -> "[" + line + "]" (2 + lineLen)
		}
		if used+delta > budget {
			return false
		}
		*dst = append(*dst, line)
		used += delta
		return true
	}

	for !addedDone || !removedDone {
		if !addedDone {
			if appendLine(&trimmed.Added, h.Added[ai]) {
				ai++
				if ai >= len(h.Added) {
					addedDone = true
				}
			} else {
				addedDone = true
			}
		}
		if !removedDone {
			if appendLine(&trimmed.Removed, h.Removed[ri]) {
				ri++
				if ri >= len(h.Removed) {
					removedDone = true
				}
			} else {
				removedDone = true
			}
		}
	}

	if hadLines && len(trimmed.Added) == 0 && len(trimmed.Removed) == 0 {
		return stateHunk{}, false
	}
	return trimmed, true
}

func BuildState(files []gitx.ChangedFile, diffs []diffparse.FileDiff) PullRequestState {
	state := PullRequestState{Kind: "pull_request_diff"}
	for _, f := range files {
		state.Files = append(state.Files, struct {
			Path   string `json:"path"`
			Status string `json:"status"`
		}{Path: f.Path, Status: string(f.Status)})
	}
	if len(diffs) == 0 {
		return state
	}

	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)

	// Measure base state once with empty Hunks ("hunks":null).
	// Converting "hunks":null (4 bytes) to "hunks":[...] (2 bytes) saves 2 bytes.
	baseLen := jsonEncodedLen(&buf, enc, state)
	currentLen := baseLen - 2
	if currentLen > maxStateChars {
		state.Truncated = true
		return state
	}

	for _, d := range diffs {
		h := stateHunk{Path: d.Path}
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

		comma := 0
		if len(state.Hunks) > 0 {
			comma = 1
		}
		hLen := jsonEncodedLen(&buf, enc, h)
		if currentLen+comma+hLen <= maxStateChars {
			state.Hunks = append(state.Hunks, h)
			currentLen += comma + hLen
			continue
		}

		state.Truncated = true
		remaining := maxStateChars - (currentLen + comma)
		if trimmed, ok := trimHunkToBudget(h, remaining, &buf, enc); ok {
			state.Hunks = append(state.Hunks, trimmed)
		}
		break
	}

	if state.Truncated && len(state.Hunks) > 0 {
		if encoded, err := json.Marshal(state); err == nil && len(encoded) > maxStateChars {
			state.Hunks = state.Hunks[:len(state.Hunks)-1]
		}
	}
	return state
}

func Evaluate(cfg config.JevConfig, state PullRequestState, apiKey, baseURL, model string, client HTTPDoer) (EvalResult, error) {
	ep, err := ResolveEndpoint(ResolveInput{
		APIKey:  apiKey,
		BaseURL: baseURL,
		Model:   model,
		Config:  cfg,
	})
	if err != nil {
		return EvalResult{}, err
	}
	return EvaluateEndpoint(cfg, state, ep, client)
}

func EvaluateEndpoint(cfg config.JevConfig, state PullRequestState, ep Endpoint, client HTTPDoer) (EvalResult, error) {
	return evaluateEndpointWithRetry(cfg, state, ep, client, defaultRetryConfig())
}

func evaluateEndpointWithRetry(cfg config.JevConfig, state PullRequestState, ep Endpoint, client HTTPDoer, retryCfg retryConfig) (EvalResult, error) {
	if len(cfg.Rules) == 0 {
		return EvalResult{Skipped: true, SkipReason: "no Jev rules configured", Provider: ep.Provider, Wire: ep.Wire}, nil
	}
	apiKey := strings.TrimSpace(ep.APIKey)
	if apiKey == "" {
		return EvalResult{Skipped: true, SkipReason: "no API key configured", Provider: ep.Provider, Wire: ep.Wire}, nil
	}
	if state.Truncated {
		var partial []config.JevRule
		for _, rule := range cfg.Rules {
			if !rule.RequireFullDiff {
				partial = append(partial, rule)
			}
		}
		if len(partial) == 0 {
			return EvalResult{Skipped: true, SkipReason: "diff truncated; rules require full diff", Truncated: true, Provider: ep.Provider, Wire: ep.Wire}, nil
		}
		cfg.Rules = partial
	}
	pending := flattenQuestions(cfg.Rules, ep.Wire)
	if ep.Wire == WireStructured {
		for _, item := range pending {
			typ := toWireQuestion(item, ep.Wire).Type
			if typ != "boolean" && typ != "noul" {
				return EvalResult{}, fmt.Errorf("%s supports boolean questions only, use TypeSafe or Vercel for rule %q", ep.Provider, item.Rule.ID)
			}
		}
	}
	answers := map[string]Answer{}
	requests := 0
	answeredModel := ""
	for _, chunk := range chunkPending(pending, MaxQuestionsPerRequest) {
		questions := map[string]Question{}
		for _, item := range chunk {
			questions[item.Key] = toWireQuestion(item, ep.Wire)
		}
		decoded, attempts, err := askWithRetry(ep, state, questions, client, retryCfg)
		requests += attempts
		if err != nil {
			return EvalResult{}, err
		}
		answeredModel = decoded.Model
		for key, answer := range decoded.Answers {
			answers[key] = answer
		}
	}
	findings, results := scoreRules(cfg.Rules, pending, answers)
	return EvalResult{
		Findings:  findings,
		Results:   results,
		Truncated: state.Truncated,
		Requests:  requests,
		Model:     answeredModel,
		Provider:  ep.Provider,
		Wire:      ep.Wire,
	}, nil
}

// Ask sends a single batch of wire-format questions for a typed state.
// Normalize boolean responses so callers can use the same scores on both APIs.
func Ask[T any](ep Endpoint, state T, questions map[string]Question, client HTTPDoer) (Response, error) {
	resp, _, err := askWithRetry(ep, state, questions, client, defaultRetryConfig())
	return resp, err
}

func askWithRetry[T any](ep Endpoint, state T, questions map[string]Question, client HTTPDoer, retryCfg retryConfig) (Response, int, error) {
	if err := validateEndpointURL(ep.URL, client != nil); err != nil {
		return Response{}, 0, err
	}
	if client == nil {
		client = defaultHTTPClient()
	}
	if ep.Wire == WireStructured {
		resp, err := askStructured(ep, state, questions, client)
		return resp, 1, err
	}
	payload := evaluationRequest[T]{Model: ep.Model, State: state, Questions: questions}
	if ep.ZeroDataRetention {
		payload.ProviderOptions = &providerOptions{Gateway: gatewayOptions{ZeroDataRetention: true}}
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return Response{}, 0, err
	}
	apiKey := strings.TrimSpace(ep.APIKey)
	resp, raw, attempts, err := doWithRetry(client, retryCfg, func() (*http.Request, error) {
		req, err := http.NewRequest(http.MethodPost, ep.URL, bytes.NewReader(body))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Authorization", "Bearer "+apiKey)
		req.Header.Set("Content-Type", "application/json")
		return req, nil
	})
	if err != nil {
		if apiKey != "" && strings.Contains(err.Error(), apiKey) {
			return Response{}, attempts, errors.New(strings.ReplaceAll(err.Error(), apiKey, "[REDACTED]"))
		}
		return Response{}, attempts, err
	}
	if resp.StatusCode >= 300 {
		if statusText := http.StatusText(resp.StatusCode); statusText != "" {
			return Response{}, attempts, fmt.Errorf("Jev request failed (HTTP %d %s)", resp.StatusCode, statusText)
		}
		return Response{}, attempts, fmt.Errorf("Jev request failed (HTTP %d)", resp.StatusCode)
	}
	if len(raw) > maxResponseBytes {
		return Response{}, attempts, fmt.Errorf("oversized Jev response")
	}
	var decoded Response
	if err := json.Unmarshal(raw, &decoded); err != nil {
		return Response{}, attempts, fmt.Errorf("Jev response: %w", err)
	}
	if decoded.Answers == nil {
		return Response{}, attempts, fmt.Errorf("Jev response did not include an answers object")
	}

	for key, answer := range decoded.Answers {
		decoded.Answers[key] = normalizeAnswer(answer)
	}
	return decoded, attempts, nil
}

type retryConfig struct {
	maxAttempts int
	baseDelay   time.Duration
	maxDelay    time.Duration
	sleep       func(time.Duration)
}

func defaultRetryConfig() retryConfig {
	return retryConfig{
		maxAttempts: maxRetryAttempts,
		baseDelay:   retryBaseDelay,
		maxDelay:    retryMaxDelay,
		sleep:       time.Sleep,
	}
}

func isRetryableStatus(code int) bool {
	return code == http.StatusTooManyRequests || (code >= 500 && code <= 599)
}

func parseRetryAfter(val string, now time.Time) (time.Duration, bool) {
	val = strings.TrimSpace(val)
	if val == "" {
		return 0, false
	}
	if secs, err := strconv.Atoi(val); err == nil {
		if secs < 0 {
			return 0, false
		}
		return time.Duration(secs) * time.Second, true
	}
	if t, err := http.ParseTime(val); err == nil {
		d := t.Sub(now)
		if d < 0 {
			return 0, true
		}
		return d, true
	}
	return 0, false
}

func retryDelay(attempt int, retryAfter string, cfg retryConfig) time.Duration {
	if d, ok := parseRetryAfter(retryAfter, time.Now()); ok {
		if d > cfg.maxDelay {
			return cfg.maxDelay
		}
		return d
	}
	delay := cfg.baseDelay
	for i := 1; i < attempt; i++ {
		delay *= 2
		if delay >= cfg.maxDelay {
			return cfg.maxDelay
		}
	}
	if delay > cfg.maxDelay {
		return cfg.maxDelay
	}
	return delay
}

func doWithRetry(client HTTPDoer, cfg retryConfig, buildReq func() (*http.Request, error)) (*http.Response, []byte, int, error) {
	if cfg.maxAttempts < 1 {
		cfg.maxAttempts = 1
	}
	if cfg.sleep == nil {
		cfg.sleep = time.Sleep
	}
	var lastErr error
	attempts := 0
	for attempt := 1; attempt <= cfg.maxAttempts; attempt++ {
		req, err := buildReq()
		if err != nil {
			return nil, nil, attempts, err
		}
		attempts++
		resp, err := client.Do(req)
		if err != nil {
			if errors.Is(err, errRedirectNotAllowed) || errors.Is(err, context.Canceled) || attempt == cfg.maxAttempts {
				return nil, nil, attempts, err
			}
			lastErr = err
			cfg.sleep(retryDelay(attempt, "", cfg))
			continue
		}
		raw, readErr := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
		resp.Body.Close()
		if readErr != nil {
			return nil, nil, attempts, fmt.Errorf("read Jev response: %w", readErr)
		}
		if isRetryableStatus(resp.StatusCode) && attempt < cfg.maxAttempts {
			cfg.sleep(retryDelay(attempt, resp.Header.Get("Retry-After"), cfg))
			continue
		}
		return resp, raw, attempts, nil
	}
	return nil, nil, attempts, lastErr
}

func flattenQuestions(rules []config.JevRule, wire string) []pendingQuestion {
	_ = wire
	var out []pendingQuestion
	for _, rule := range rules {
		if rule.MultiQuestion() {
			for i, q := range rule.Questions {
				out = append(out, pendingQuestion{
					Key:      fmt.Sprintf("%s__q%d", rule.ID, i),
					Rule:     rule,
					Index:    i,
					Question: q,
				})
			}
			continue
		}
		out = append(out, pendingQuestion{
			Key:    rule.ID,
			Rule:   rule,
			Index:  0,
			Single: true,
			Question: config.JevQuestion{
				Question: rule.Instructions,
				Weight:   1,
			},
		})
	}
	return out
}

func toWireQuestion(item pendingQuestion, wire string) Question {
	rule := item.Rule
	qType := rule.Type
	if item.Single {
		if qType == "" {
			qType = "noul"
		}
	} else {
		qType = "noul"
	}
	if wire == WireEvaluate || wire == WireStructured {
		switch qType {
		case "noul", "boolean":
			qType = "boolean"
		}
	} else if qType == "boolean" {
		qType = "noul"
	}
	instructions := item.Question.Question
	if item.Single {
		instructions = rule.Instructions
	}
	return Question{Type: qType, Instructions: instructions, Criteria: rule.Criteria}
}

func normalizeAnswer(answer Answer) Answer {
	if answer.Noul == nil && answer.Probability != nil {
		answer.Noul = answer.Probability
	}
	if answer.Noul == nil && answer.Boolean != nil {
		v := 0.0
		if *answer.Boolean {
			v = 1
		}
		answer.Noul = &v
	}
	if answer.Confidence == nil && answer.Choice != "" && len(answer.Probabilities) > 0 {
		if p, ok := answer.Probabilities[answer.Choice]; ok {
			answer.Confidence = &p
		}
	}
	if answer.Confidence == nil && answer.Score != nil && len(answer.Probabilities) > 0 {
		maxP := 0.0
		for _, p := range answer.Probabilities {
			if p > maxP {
				maxP = p
			}
		}
		answer.Confidence = &maxP
	}
	if answer.Type == "boolean" {
		answer.Type = "noul"
	}
	return answer
}

func chunkPending(items []pendingQuestion, size int) [][]pendingQuestion {
	var chunks [][]pendingQuestion
	for i := 0; i < len(items); i += size {
		end := i + size
		if end > len(items) {
			end = len(items)
		}
		chunks = append(chunks, items[i:end])
	}
	return chunks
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

func scoreRules(rules []config.JevRule, pending []pendingQuestion, answers map[string]Answer) ([]Finding, []RuleEval) {
	byRule := map[string][]pendingQuestion{}
	for _, item := range pending {
		byRule[item.Rule.ID] = append(byRule[item.Rule.ID], item)
	}
	var findings []Finding
	var results []RuleEval
	for _, rule := range rules {
		items := byRule[rule.ID]
		if rule.MultiQuestion() {
			eval, finding := scoreWeighted(rule, items, answers)
			results = append(results, eval)
			if finding != nil {
				findings = append(findings, *finding)
			}
			continue
		}
		singleFindings := findingsFromAnswers([]config.JevRule{rule}, answers)
		findings = append(findings, singleFindings...)
		if answer, ok := answers[rule.ID]; ok {
			eval := RuleEval{RuleID: rule.ID}
			if p, ok := probabilityOf(answer); ok {
				eval.Score = p
				eval.Questions = []QuestionScore{{
					Key: rule.ID, Question: rule.Instructions, Weight: 1, Probability: p, Value: p,
				}}
			}
			if len(singleFindings) > 0 {
				eval.Severity = singleFindings[0].Severity
			}
			results = append(results, eval)
		}
	}
	return findings, results
}

func scoreWeighted(rule config.JevRule, items []pendingQuestion, answers map[string]Answer) (RuleEval, *Finding) {
	eval := RuleEval{RuleID: rule.ID}
	var weightSum, weighted float64
	for _, item := range items {
		answer, ok := answers[item.Key]
		if !ok {
			finding := Finding{RuleID: rule.ID, Severity: "error", Message: "Jev returned no answer for " + item.Key}
			eval.Severity = "error"
			return eval, &finding
		}
		prob, ok := probabilityOf(answer)
		if !ok {
			finding := Finding{RuleID: rule.ID, Severity: "error", Message: "Jev answer for " + item.Key + " was not a noul/boolean probability"}
			eval.Severity = "error"
			return eval, &finding
		}
		value := prob
		if item.Question.Invert {
			value = 1 - prob
		}
		weight := item.Question.Weight
		if weight <= 0 {
			weight = 1
		}
		eval.Questions = append(eval.Questions, QuestionScore{
			Key:         item.Key,
			Question:    item.Question.Question,
			Weight:      weight,
			Probability: prob,
			Invert:      item.Question.Invert,
			Value:       value,
		})
		weightSum += weight
		weighted += weight * value
	}
	if weightSum == 0 {
		finding := Finding{RuleID: rule.ID, Severity: "error", Message: "weighted rule " + rule.ID + " has no positive weights"}
		eval.Severity = "error"
		return eval, &finding
	}
	eval.Score = weighted / weightSum
	if rule.Combine == "all" {
		// Every condition must independently clear the same threshold.
		eval.Score = 1
		for _, q := range eval.Questions {
			eval.Score = min(eval.Score, q.Value)
		}
	}
	sev := gate(eval.Score, rule.FailThreshold, rule.WarnThreshold)
	eval.Severity = sev
	if sev == "" {
		return eval, nil
	}
	finding := Finding{
		RuleID:   rule.ID,
		Severity: sev,
		Message:  fmt.Sprintf("%s (score %.3f)", rule.Message, eval.Score),
	}
	return eval, &finding
}

func probabilityOf(answer Answer) (float64, bool) {
	if answer.Noul != nil {
		return *answer.Noul, true
	}
	if answer.Probability != nil {
		return *answer.Probability, true
	}
	return 0, false
}

func findingsFromAnswers(rules []config.JevRule, answers map[string]Answer) []Finding {
	var findings []Finding
	for _, rule := range rules {
		answer, ok := answers[rule.ID]
		if !ok {
			findings = append(findings, Finding{RuleID: rule.ID, Severity: "error", Message: "Jev returned no answer for " + rule.ID})
			continue
		}
		answer = normalizeAnswer(answer)
		switch rule.Type {
		case "noul", "boolean", "":
			if (answer.Type != "" && answer.Type != "noul" && answer.Type != "boolean") || answer.Noul == nil {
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

func defaultHTTPClient() *http.Client {
	return &http.Client{
		Timeout: 30 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return errRedirectNotAllowed
		},
	}
}

func validateEndpointURL(rawURL string, allowHTTP bool) error {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" {
		return fmt.Errorf("Jev endpoint URL is required")
	}
	parsed, err := url.Parse(trimmed)
	if err != nil {
		return fmt.Errorf("invalid Jev endpoint URL: %w", err)
	}
	if parsed.User != nil {
		return fmt.Errorf("Jev endpoint URL must not include embedded credentials")
	}
	host := parsed.Hostname()
	if host == "" {
		return fmt.Errorf("Jev endpoint URL must include a host")
	}
	switch strings.ToLower(parsed.Scheme) {
	case "https":
		return nil
	case "http":
		if allowHTTP || isLoopbackHost(host) {
			return nil
		}
		return fmt.Errorf("Jev endpoint URL must use https (got %q)", parsed.Scheme)
	default:
		return fmt.Errorf("Jev endpoint URL must use https (got %q)", parsed.Scheme)
	}
}

func isLoopbackHost(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
