// Package llm is the shared structured-output transport. It never returns provider
// response bodies or network errors that could expose request data.
package llm

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
)

const (
	OpenAIModel    = "gpt-5.4-mini"
	AnthropicModel = "claude-sonnet-4-6"
)

type Doer interface {
	Do(*http.Request) (*http.Response, error)
}

func Endpoint(provider string) string {
	switch provider {
	case "anthropic":
		return "https://api.anthropic.com/v1/messages"
	case "openai":
		return "https://api.openai.com/v1/chat/completions"
	case "vercel":
		return "https://ai-gateway.vercel.sh/v1/chat/completions"
	default:
		return ""
	}
}

func Complete(client Doer, provider, model, key, instructions, name string, schema map[string]any, data []byte, out any) string {
	if Endpoint(provider) == "" || key == "" {
		return "invalid model provider or key"
	}
	user := map[string]string{"role": "user", "content": string(data)}
	payload := map[string]any{"model": model}
	endpoint := Endpoint(provider)
	if provider == "anthropic" {
		payload["system"] = instructions
		payload["messages"] = []any{user}
		payload["max_tokens"] = 1200
		payload["output_config"] = map[string]any{"format": map[string]any{"type": "json_schema", "schema": schema}}
	} else {
		payload["store"] = false
		payload["messages"] = []any{map[string]string{"role": "system", "content": instructions}, user}
		payload["max_completion_tokens"] = 2000
		// Reasoning shares the completion budget with the short JSON answer.
		if provider == "vercel" && model == "amazon/ergo-1.0" && (name == "review_advice" || name == "prove_inputs") {
			payload["reasoning"] = map[string]string{"effort": "low"}
		}
		payload["response_format"] = map[string]any{"type": "json_schema", "json_schema": map[string]any{"name": name, "strict": true, "schema": schema}}
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return "invalid input"
	}
	req, err := http.NewRequest(http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return "invalid request"
	}
	req.Header.Set("Content-Type", "application/json")
	if provider == "anthropic" {
		req.Header.Set("anthropic-version", "2023-06-01")
		req.Header.Set("x-api-key", key)
	} else {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	res, err := client.Do(req)
	if err != nil {
		return "request failed"
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return fmt.Sprintf("HTTP %d", res.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(res.Body, (256<<10)+1))
	var response struct {
		Choices []struct {
			Message struct{ Content string }
			Finish  string `json:"finish_reason"`
		}
		Content []struct{ Type, Text string }
		Stop    string `json:"stop_reason"`
	}
	const invalid = "invalid or incomplete response"
	if err != nil || len(raw) > 256<<10 || json.Unmarshal(raw, &response) != nil {
		return invalid
	}
	var text string
	if provider == "anthropic" {
		if response.Stop != "end_turn" || len(response.Content) != 1 || response.Content[0].Type != "text" {
			return invalid
		}
		text = response.Content[0].Text
	} else {
		if len(response.Choices) != 1 || response.Choices[0].Finish != "stop" {
			return invalid
		}
		text = response.Choices[0].Message.Content
	}

	if json.Unmarshal([]byte(text), out) != nil {
		return invalid
	}
	return ""
}
