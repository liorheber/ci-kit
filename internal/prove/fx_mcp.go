package prove

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime"
	"net/http"
	"unicode/utf8"
)

const fxProbeSchema = `{
	"name":"probe",
	"description":"Compare proposed calls on the two revisions. Inspect callers and setup when needed, then use the feedback to refine your next calls.",
	"inputSchema":{
		"type":"object",
		"properties":{
			"strategy":{"type":"string"},
			"calls":{"type":"array","items":{"type":"string"}},
			"inspect":{"type":"boolean"}
		},
		"required":["strategy","calls"],
		"additionalProperties":false
	}
}`

func fxMCPVersion(v string) bool {
	switch v {
	case "2025-03-26", "2025-06-18", "2025-11-25":
		return true
	}
	return false
}

// fxMCP serves one stateless, JSON-only Streamable HTTP endpoint behind
// the private loopback listener. The comparison owns the execution budget.
func fxMCP(ctx context.Context, invoke func([]byte) ([]byte, error)) http.Handler {
	// Only one request may update this comparison's coverage at a time.
	busy := make(chan struct{}, 1)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", "POST")
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if media, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); media != "application/json" {
			w.WriteHeader(http.StatusUnsupportedMediaType)
			return
		}
		b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 128<<10))
		if err != nil {
			w.WriteHeader(http.StatusRequestEntityTooLarge)
			return
		}

		const rpc = "2.0"
		w.Header().Set("Content-Type", "application/json")
		out := json.NewEncoder(w)
		var id json.RawMessage
		fail := func(code int, message string) {
			_ = out.Encode(map[string]any{"jsonrpc": rpc, "id": id, "error": map[string]any{"code": code, "message": message}})
		}
		if !utf8.Valid(b) || !json.Valid(b) {
			fail(-32700, "Parse error")
			return
		}
		dec := json.NewDecoder(bytes.NewReader(b))
		dec.UseNumber()
		var req map[string]json.RawMessage
		if !uniqueJSON(dec, 0) || json.Unmarshal(b, &req) != nil || string(req["jsonrpc"]) != `"2.0"` {
			fail(-32600, "Invalid Request")
			return
		}
		var method string
		if json.Unmarshal(req["method"], &method) != nil || method == "" || req["result"] != nil || req["error"] != nil {
			fail(-32600, "Invalid Request")
			return
		}
		// fx probes a newer protocol with server/discover before falling
		// back to initialize on a JSON-RPC "method not found" response.
		if v := r.Header.Get("MCP-Protocol-Version"); method != "server/discover" && v != "" && !fxMCPVersion(v) {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if req["id"] == nil {
			if method == "notifications/initialized" {
				w.WriteHeader(http.StatusAccepted)
			} else {
				w.WriteHeader(http.StatusBadRequest)
			}
			return
		}
		// Retain the original wire ID even for integers above 2^53.
		rawID := req["id"]
		var number int64
		if rawID[0] != '"' && (string(rawID) == "null" || json.Unmarshal(rawID, &number) != nil) {
			fail(-32600, "Invalid Request")
			return
		}
		id = rawID
		var params map[string]json.RawMessage
		if v := req["params"]; v != nil && (json.Unmarshal(v, &params) != nil || params == nil) {
			fail(-32602, "Invalid params")
			return
		}
		result := map[string]any{}
		switch method {
		case "initialize":
			var version string
			if json.Unmarshal(params["protocolVersion"], &version) != nil || version == "" {
				fail(-32602, "Invalid params")
				return
			}
			if !fxMCPVersion(version) {
				version = "2025-11-25"
			}
			result["protocolVersion"] = version
			result["capabilities"] = map[string]any{"tools": struct{}{}}
			result["serverInfo"] = map[string]string{"name": "ci-kit-prove", "version": "1"}
		case "ping":
		case "tools/list":
			result["tools"] = []json.RawMessage{json.RawMessage(fxProbeSchema)}
		case "tools/call":
			args := params["arguments"]
			if string(params["name"]) != `"probe"` || !fxProbeArguments(args) {
				fail(-32602, "Invalid probe arguments")
				return
			}
			select {
			case busy <- struct{}{}:
				defer func() { <-busy }()
			default:
				fail(-32000, "Probe already running")
				return
			}
			if ctx.Err() != nil || r.Context().Err() != nil {
				fail(-32000, "Comparison stopped")
				return
			}
			text, err := invoke(args)
			if err != nil || len(text) > 64<<10 || !utf8.Valid(text) {
				// Never echo internal errors or partial guest output.
				text = []byte("Probe unavailable")
				result["isError"] = true
			}
			result["content"] = []map[string]string{{"type": "text", "text": string(text)}}
		default:
			fail(-32601, "Method not found")
			return
		}
		_ = out.Encode(map[string]any{"jsonrpc": rpc, "id": id, "result": result})
	})
}

// Enforce the advertised shape before passing raw bytes to the proposal
// validator. A valid envelope grants no permission to run a particular call.
func fxProbeArguments(raw []byte) bool {
	var args map[string]any
	if json.Unmarshal(raw, &args) != nil {
		return false
	}
	if _, ok := args["strategy"].(string); !ok {
		return false
	}
	calls, ok := args["calls"].([]any)
	if !ok || len(calls) > 12 {
		return false
	}
	for _, value := range calls {
		s, ok := value.(string)
		if !ok || len(s) > 4096 {
			return false
		}
	}
	if _, ok := args["inspect"].(bool); ok {
		delete(args, "inspect")
	}
	return len(args) == 2
}
