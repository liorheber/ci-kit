package main

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func TestFrozenLayout(t *testing.T) {
	const index = `{"id":"opaque","source":"BugsJS","control":false,"go_import":"example.org/team/project","resolve_js":true,"selection_ms":1,"proposal_count":1}`
	load := func(data string) ([]entry, error) {
		return loadIndex([]byte(data), fmt.Sprintf("%x", sha256.Sum256([]byte(data))))
	}
	for _, path := range []string{"../project", "a./b", "--trust", "a b", "root//x", "bad.", "/absolute", strings.Repeat("a", 241)} {
		if _, err := load(strings.Replace(index, "example.org/team/project", path, 1)); err == nil {
			t.Fatalf("invalid path %s accepted", path)
		}
	}
	rows, err := load(index)
	if err != nil {
		t.Fatal(err)
	}
	const layout = " --go-import example.org/team/project --resolve-js"
	base, head := strings.Repeat("a", 40), strings.Repeat("b", 40)
	prefix := "ci-kit prove --trust --base " + base + " --head " + head
	token := base64.RawURLEncoding.EncodeToString([]byte(`{"path":"src.js","function":"price","args":[1]}`))
	for _, suffix := range []string{layout, "", " --resolve-js", layout + " --node-modules", " --go-import other --resolve-js"} {
		runs := 0
		s := evaluate(rows, func(_ context.Context, q request) (response, error) {
			switch q.Task {
			case "verify":
				return response{Base: base, Head: head, BaseTest: "pass", HeadTest: "assertion_failed"}, nil
			case "judge":
				return response{Relevant: true}, nil
			}
			runs++
			c := change{"src.js", "price", call{Args: []any{json.Number("1")}}, map[string]any{"kind": "return", "value": 1}, map[string]any{"kind": "return", "value": 2}, prefix + " --replay " + token + suffix}
			r := report{Command: "prove", Base: base, Head: head, Compared: 1, Changes: []change{c}, Status: "changed"}
			want := prefix + " --replay " + token + layout + " --json"
			if runs == 1 {
				want = prefix + layout + " --proposals /opt/proposals.jsonl --json"
				r.ProposalsLoaded = 1
				r.Sources = map[string]int{"proposed": 1}
			}
			if strings.Join(q.Argv, " ") != want {
				t.Fatal(q.Argv)
			}
			one := 1
			return response{Exit: &one, Report: r}, nil
		})
		if suffix == layout {
			if s.Hits != 1 || runs != 2 {
				t.Fatal(s, runs)
			}
		} else if s.InvalidReplays != 1 || s.Hits != 0 || runs != 1 {
			t.Fatal(s, runs)
		}
	}
}
