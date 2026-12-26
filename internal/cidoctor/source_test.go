package cidoctor

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSourceBoundaries(t *testing.T) {
	clearModels(t)
	t.Setenv("AI_GATEWAY_API_KEY", "fixture-key")
	r, run := historyFixture()
	r.Findings = []Finding{diagnose("src/cart.ts(6,8): error TS2345: cannot pass string")}
	r.decide()
	if path, line := sourceLocation(r.Findings); path != "src/cart.ts" || line != 6 {
		t.Fatal(path, line)
	}
	for _, invalid := range []string{"../bad.go", "/root/main.go", "./vendor/util.go", "pkg/.env.go", "lib/node_modules/a.ts", "a.yml", "go.mod", "x/../../foo.go"} {
		if got, _ := sourceLocation([]Finding{{Category: "build", Evidence: invalid + ":1: unknown"}}); got != "" {
			t.Errorf("accepted %s", got)
		}
	}
	for _, name := range []string{"snippet", "fork", "symlink", "large"} {
		t.Run(name, func(t *testing.T) {
			current := run
			if name == "fork" {
				current.HeadRepo.FullName = "elsewhere/fork"
			}
			text := "outside-window\nsecond\nthird\npassword=do-not-send\nfixture-key\ncart.push(price)\ngithub-fixture\n8\n9\n10\noutside-window"
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				if req.Method != "GET" || name == "fork" {
					t.Error("unexpected GitHub access")
				}
				switch req.URL.Path {
				case "/git/commits/" + run.SHA:
					fmt.Fprint(w, `{"tree":{"sha":"pinned"}}`)
				case "/git/trees/pinned":
					mode, size := "100644", len(text)
					if name == "large" {
						size = 999999
					}
					if name == "symlink" {
						mode = "120000"
					}
					fmt.Fprintf(w, `{"tree":[{"path":"src/cart.ts","type":"blob","sha":"file","mode":%q,"size":%d}]}`, mode, size)
				case "/git/blobs/file":
					if name != "snippet" {
						t.Error("unexpected blob")
					}
					json.NewEncoder(w).Encode(map[string][]byte{"content": []byte(text)})
				default:
					t.Error(req.URL)
				}
			}))
			defer server.Close()
			c := client{http: server.Client(), base: server.URL, token: "github-fixture"}
			report := r
			opt := Options{AI: true, Source: true, transport: modelTransport(func(req *http.Request) *http.Response {
				raw, _ := io.ReadAll(req.Body)
				if has(string(raw), "outside-window", "github-fixture", "fixture-key", "do-not-send") {
					t.Error("secret or extra line in request")
				}
				if req.URL.Path == "/v1/evaluate" {
					if strings.Contains(string(raw), "cart.push") {
						t.Error("sent source to Jev")
					}
					return reply(`{"answers":{"retry":{"probability":0.04},"fix":{"probability":0.97}}}`)
				}
				if strings.Contains(string(raw), "cart.push") != (name == "snippet") {
					t.Error(string(raw))
				}
				return explanation("fix", false)
			})}
			report.assess(opt, func() (string, []string) { return c.snippet(report, current) })
			out, _ := json.Marshal(report)
			if report.Decision != "fix" || (report.Analysis.Source == "src/cart.ts:6") != (name == "snippet") || strings.Contains(string(out), "cart.push") {
				t.Fatal(string(out))
			}
		})
	}
}
