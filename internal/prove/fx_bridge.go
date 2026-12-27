package prove

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// fx owns the native tool loop. Its local model connection translates the
// selected provider's structured choices into one fixed tool. It cannot
// forward arbitrary messages, shell requests or profile data to a provider.
const fxTool = "mcp_prove_probe"
const fxTask = "Investigate the changed behavior. Use the probe tool, review each observation and refine the next probe."

func fxAllowed(r *http.Request, host, prefix string) bool {
	return r.Method == http.MethodPost && r.Host == host && len(r.Header.Values("Origin")) == 0 &&
		r.URL.RawQuery == "" && !r.URL.ForceQuery && r.URL.RawPath == "" &&
		(r.URL.Path == prefix+"/mcp" || r.URL.Path == prefix+"/model/chat/completions")
}

func (x *investigation) execute() error {
	dir, err := os.MkdirTemp("", "ci-kit-fx-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return err
	}
	defer listener.Close()
	var random [32]byte
	if _, err = rand.Read(random[:]); err != nil {
		return err
	}
	prefix := "/" + hex.EncodeToString(random[:])
	host := listener.Addr().String()
	base := "http://" + host + prefix
	ctx, cancel := context.WithCancel(x.ctx)
	defer cancel()
	parent := x.ctx
	x.ctx = ctx
	defer func() { x.ctx = parent }()
	work := filepath.Join(dir, "work")
	home := filepath.Join(dir, "profile")
	if err = fxProfile(work, home, base, x.options.AIRounds); err != nil {
		return err
	}

	// Serialise the two protocol endpoints and join in-flight work before
	// returning the comparison to the caller, including on timeouts.
	var mu sync.Mutex
	mcp := fxMCP(ctx, x.probe)
	bridge := fxBridge{agent: x}
	server := &http.Server{ErrorLog: log.New(io.Discard, "", 0), ReadHeaderTimeout: 2 * time.Second, ReadTimeout: 5 * time.Second, IdleTimeout: 5 * time.Second, MaxHeaderBytes: 16 << 10}
	server.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !fxAllowed(r, host, prefix) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		mu.Lock()
		defer mu.Unlock()
		if ctx.Err() != nil {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		if r.URL.Path == prefix+"/mcp" {
			mcp.ServeHTTP(w, r)
			return
		}
		bridge.chat(ctx, w, r)
	})
	go server.Serve(listener)
	cmd := exec.CommandContext(ctx, x.options.fxPath, "ask", "--json", "--no-save", "--ask", "--provider", "local", "--model", "planner", "--system", fxTask)
	cmd.Dir = work
	cmd.Env = []string{"HOME=" + work, "FX_HOME=" + home, "TMPDIR=" + work, "PATH=/usr/bin:/bin", "TERM=dumb", "SHELL=/bin/sh", "NO_COLOR=1"}
	cmd.Stdin = strings.NewReader(fxTask)
	cmd.WaitDelay = time.Second
	stopChildren(cmd)
	out := limitedBuffer{limit: 512 << 10}
	cmd.Stdout = &out
	err = cmd.Run()
	cancel()
	server.Close()
	mu.Lock()
	defer mu.Unlock()
	if err != nil || !bridge.finished || x.pending != nil {
		return errors.New("fx did not finish")
	}
	return validateFXResult(out.buf.Bytes(), len(x.history))
}

func fxProfile(work, home, base string, rounds int) error {
	for _, d := range []string{work, filepath.Join(work, ".git"), home, filepath.Join(home, "skills")} {
		if err := os.Mkdir(d, 0700); err != nil {
			return err
		}
	}
	settings := map[string]any{
		"provider": "local", "models": map[string]string{"local": "planner"},
		"permission_mode": "ask", "max_agent_steps": rounds + 2,
		"permission": map[string]string{"*": "deny", "toolbox": "allow", fxTool: "allow"},
		"providers": map[string]any{"local": map[string]any{
			"protocol": "openai-chat-completions", "base_url": base + "/model", "auth": map[string]string{"type": "none"},
			"model_metadata": map[string]any{"planner": map[string]any{"context_window": 128000, "max_output_tokens": 4096, "supports_tool_use": true}},
		}},
	}
	mcp := map[string]any{"mcpServers": map[string]any{"prove": map[string]string{"type": "http", "url": base + "/mcp"}}}
	for name, config := range map[string]any{"settings.json": settings, "mcp.json": mcp} {
		b, err := json.Marshal(config)
		if err != nil {
			return err
		}
		if err = os.WriteFile(filepath.Join(home, name), b, 0600); err != nil {
			return err
		}
	}
	return nil
}

func fxDecode(raw []byte, dst any) bool {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	return uniqueJSON(dec, 0) && json.Unmarshal(raw, dst) == nil
}

func validateFXResult(raw []byte, n int) error {
	var result struct {
		ExitCode  *int                            `json:"exit_code"`
		Final     string                          `json:"final_output"`
		Partial   bool                            `json:"partial"`
		Tools     []struct{ Name, Status string } `json:"tool_calls"`
		Subagents []json.RawMessage               `json:"subagents"`
	}
	bad := errors.New("unverified fx session")
	if !fxDecode(raw, &result) || result.ExitCode == nil || *result.ExitCode != 0 || result.Partial || result.Final != "done" || len(result.Tools) != n || len(result.Subagents) != 0 {
		return bad
	}
	for _, tool := range result.Tools {
		if tool.Name != fxTool || tool.Status != "success" {
			return bad
		}
	}
	return nil
}

type fxBridge struct {
	agent    *investigation
	finished bool
}

// Require fx to return the last observation for the exact issued tool call.
// Never give the selected provider raw messages or unvalidated tool text.
func (b *fxBridge) next(raw []byte) bool {
	var req struct {
		Model    string
		Stream   bool
		Messages []struct {
			Role    string
			Content json.RawMessage
			ID      string `json:"tool_call_id"`
		}
	}
	if b.finished || b.agent.pending != nil || !fxDecode(raw, &req) || req.Model != "planner" || !req.Stream || len(req.Messages) == 0 {
		return false
	}
	last := req.Messages[len(req.Messages)-1]
	var text string
	if json.Unmarshal(last.Content, &text) != nil {
		return false
	}
	n := len(b.agent.history)
	if n == 0 {
		return last.Role == "user" && text == fxTask
	}
	if last.Role != "tool" || last.ID != fmt.Sprintf("probe%d", n) {
		return false
	}
	var result struct {
		Server, Tool string
		Result       struct {
			IsError bool
			Content []struct{ Type, Text string }
		}
	}
	if !fxDecode([]byte(text), &result) || result.Server != "prove" || result.Tool != fxTool || result.Result.IsError || len(result.Result.Content) != 1 {
		return false
	}
	c := result.Result.Content[0]
	return c.Type == "text" && c.Text == encode(b.agent.history[n-1])
}

// fx's OpenAI-compatible connection expects a streamed delta followed by
// a finish reason. Only validated arguments ever enter the toolbox.
func (b *fxBridge) chat(ctx context.Context, w http.ResponseWriter, r *http.Request) {
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	if err != nil || !b.next(raw) {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	action := b.agent.decide(ctx)
	var delta map[string]any
	reason := "stop"
	if action == nil {
		b.finished = true
		delta = map[string]any{"role": "assistant", "content": "done"}
	} else {
		reason = "tool_calls"
		id := fmt.Sprintf("probe%d", len(b.agent.history)+1)
		args := encode(map[string]any{"run": fxTool, "arguments": action})
		delta = map[string]any{"role": "assistant", "tool_calls": []any{map[string]any{
			"index": 0, "id": id, "type": "function", "function": map[string]string{"name": "toolbox", "arguments": args},
		}}}
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	send := func(part map[string]any, finish any) {
		choice := map[string]any{"index": 0, "delta": part, "finish_reason": finish}
		fmt.Fprintf(w, "data: %s\n\n", encode(map[string]any{"id": "prove", "object": "chat.completion.chunk", "model": "planner", "choices": []any{choice}}))
	}
	send(delta, nil)
	send(map[string]any{}, reason)
	fmt.Fprint(w, "data: [DONE]\n\n")
}
