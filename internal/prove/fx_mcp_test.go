package prove

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const fxTestArguments = `{"strategy":"boundary","inspect":true,"calls":["{\"args\":[{\"z\":2,\"a\":1}]}"]}`
const fxTestRequest = `{"jsonrpc":"2.0","id":9007199254740993,"method":"tools/call","params":{"name":"probe","_meta":{"progressToken":3},"arguments":` + fxTestArguments + `}}`

func TestFXMCPHandshakeAndProbe(t *testing.T) {
	got := make(chan string, 1)
	const feedback = `{"calls":[{"status":"same","head":[7]}]}`
	s := httptest.NewServer(fxMCP(context.Background(), func(b []byte) ([]byte, error) {
		got <- string(b)
		return []byte(feedback), nil
	}))
	defer s.Close()
	post := func(msg string, status int) map[string]json.RawMessage {
		t.Helper()
		req, err := http.NewRequest(http.MethodPost, s.URL, strings.NewReader(msg))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json; charset=utf-8")
		req.Header.Set("Accept", "application/json, text/event-stream")
		if strings.Contains(msg, "server/discover") {
			req.Header.Set("MCP-Protocol-Version", "2026-07-28")
		}
		res, err := s.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, err := io.ReadAll(res.Body)
		if err != nil || res.StatusCode != status || res.Header.Get("Cache-Control") != "no-store" {
			t.Fatal(err, res.StatusCode)
		}
		if status == http.StatusAccepted {
			if len(b) != 0 {
				t.Fatalf("notification received response %q", b)
			}
			return nil
		}
		var obj map[string]json.RawMessage
		if res.Header.Get("Content-Type") != "application/json" || json.Unmarshal(b, &obj) != nil || string(obj["jsonrpc"]) != `"2.0"` {
			t.Fatalf("bad response %q", b)
		}
		return obj
	}
	// fx first tries discovery before falling back to initialize.
	discover := post(`{"jsonrpc":"2.0","id":"req","method":"server/discover"}`, 200)
	if !strings.Contains(string(discover["error"]), "-32601") || string(discover["id"]) != `"req"` {
		t.Fatal(encode(discover))
	}
	for v, negotiated := range map[string]string{"2025-11-25": "2025-11-25", "2025-06-18": "2025-06-18", "future": "2025-11-25"} {
		message := `{"jsonrpc":"2.0","id":0,"method":"initialize","params":{"protocolVersion":"` + v + `","capabilities":{},"clientInfo":{"name":"fx","version":"test"}}}`
		init := post(message, 200)
		var result struct {
			ProtocolVersion string
			Capabilities    map[string]json.RawMessage
		}
		if json.Unmarshal(init["result"], &result) != nil || result.ProtocolVersion != negotiated || len(result.Capabilities) != 1 || result.Capabilities["tools"] == nil {
			t.Fatal(encode(init))
		}
	}
	post(`{"jsonrpc":"2.0","method":"notifications/initialized"}`, 202)
	list := post(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`, 200)
	var tools struct {
		Tools []struct {
			Name        string
			InputSchema struct {
				AdditionalProperties bool
				Required             []string
				Properties           map[string]any
			}
		}
	}
	if json.Unmarshal(list["result"], &tools) != nil || len(tools.Tools) != 1 || tools.Tools[0].Name != "probe" {
		t.Fatal(encode(list))
	}
	schema := tools.Tools[0].InputSchema
	if schema.AdditionalProperties || len(schema.Properties) != 3 || strings.Join(schema.Required, ",") != "strategy,calls" {
		t.Fatal(encode(schema))
	}
	response := post(fxTestRequest, 200)
	var result struct{ Content []struct{ Type, Text string } }
	if string(response["id"]) != "9007199254740993" || json.Unmarshal(response["result"], &result) != nil || len(result.Content) != 1 || result.Content[0].Type != "text" || result.Content[0].Text != feedback {
		t.Fatal(encode(response))
	}
	if len(got) != 1 || <-got != fxTestArguments {
		t.Fatal("probe arguments were changed or omitted")
	}
}

func fxMCPPost(h http.Handler, body string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	r := httptest.NewRequest("POST", "/", strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("MCP-Protocol-Version", "2025-11-25")
	h.ServeHTTP(w, r)
	return w
}

func TestFXMCPInvalidRequests(t *testing.T) {
	h := fxMCP(context.Background(), func([]byte) ([]byte, error) { t.Fatal("unexpected invocation"); return nil, nil })
	for _, tc := range []struct {
		method, media, version, body string
		status                       int
	}{
		{"GET", "", "", "", 405},
		{"POST", "text/plain", "", fxTestRequest, 415},
		{"POST", "application/json", "future", fxTestRequest, 400},
		{"POST", "application/json", "", strings.Repeat(" ", 128<<10) + fxTestRequest, 413},
		{"POST", "application/json", "", strings.Replace(fxTestRequest, `"id":9007199254740993,`, "", 1), 400},
	} {
		r := httptest.NewRequest(tc.method, "/", strings.NewReader(tc.body))
		r.Header.Set("Content-Type", tc.media)
		r.Header.Set("MCP-Protocol-Version", tc.version)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != tc.status {
			t.Fatalf("%s %d, want %d", tc.method, w.Code, tc.status)
		}
	}
	for _, body := range []string{
		fxTestRequest + "{}", "[" + fxTestRequest + "]", "{", "\xff", strings.Replace(fxTestRequest, "9007199254740993", "null", 1),
		strings.Replace(fxTestRequest, "probe", "unknown", 1),
		strings.Replace(fxTestRequest, "tools/call", "files/read", 1),
		strings.Replace(fxTestRequest, `"calls":`, `"c\u0061lls":[],"calls":`, 1),
		strings.Replace(fxTestRequest, "true", "null", 1),
		strings.Replace(fxTestRequest, "boundary", strings.Repeat("x", 10)+`","extra":"bad`, 1),
		strings.Replace(fxTestRequest, "boundary", `invalid","Calls":"bad`, 1),
		strings.Replace(fxTestRequest, fxTestArguments, `{"calls":[]}`, 1),
		strings.Replace(fxTestRequest, fxTestArguments, `{"strategy":"test","calls":[null]}`, 1),
		strings.Replace(fxTestRequest, fxTestArguments, `{"strategy":"test","calls":["`+strings.Repeat("a", 4097)+`"]}`, 1),
		strings.Replace(fxTestRequest, fxTestArguments, `{"strategy":"test","calls":[`+strings.Repeat(`"a",`, 12)+`"a"]}`, 1),
	} {
		w := fxMCPPost(h, body)
		if w.Code != 200 || !json.Valid(w.Body.Bytes()) || !strings.Contains(w.Body.String(), `"error":`) {
			t.Fatal(w.Code, w.Body.String())
		}
	}
}

func TestFXMCPProbeLimits(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	started, finish := make(chan struct{}), make(chan struct{})
	h := fxMCP(ctx, func([]byte) ([]byte, error) {
		close(started)
		<-finish
		return []byte("private partial data"), errors.New("private error")
	})
	done := make(chan string, 1)
	go func() { done <- fxMCPPost(h, fxTestRequest).Body.String() }()
	<-started
	busy := fxMCPPost(h, fxTestRequest).Body.String()
	close(finish)
	failed := <-done
	cancel()
	stopped := fxMCPPost(h, fxTestRequest).Body.String()
	if !strings.Contains(busy, "-32000") || !strings.Contains(stopped, "-32000") || strings.Contains(failed, "private") || !strings.Contains(failed, `"isError":true`) {
		t.Fatal(busy, failed, stopped)
	}
	for _, bad := range [][]byte{{255}, make([]byte, (64<<10)+1)} {
		handler := fxMCP(context.Background(), func([]byte) ([]byte, error) { return bad, nil })
		if !strings.Contains(fxMCPPost(handler, fxTestRequest).Body.String(), `"isError":true`) {
			t.Fatal("accepted invalid probe output")
		}
	}
}
