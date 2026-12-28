package changefacts

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/liorheber/ci-kit/internal/diffparse"
)

func TestMovedFlagsAndPrivateValues(t *testing.T) {
	facts := Reconcile([]Fact{{Kind: "option", Name: "--summary", Change: "removed"}, {Kind: "option", Name: "--summary", Change: "added"}, {Kind: "option", Name: "--out", Change: "added"}})
	if len(facts) != 1 || facts[0].Name != "--out" {
		t.Fatal(facts)
	}
	h := []diffparse.Hunk{{Lines: []diffparse.Line{
		{Kind: diffparse.KindAdd, NewLine: 1, Text: `f.String("out", "private", "password=hide")`},
		{Kind: diffparse.KindAdd, NewLine: 2, Text: `f.Bool("enable", false, "enable draft previews")`},
	}}}
	got := Diff("cmd/a.go", "base", "head", h)
	if len(got) != 2 || got[1].After != "false" || got[1].Purpose != "enable draft previews" {
		t.Fatal(got)
	}
	raw, _ := json.Marshal(got)
	for _, bad := range []string{"private", "hide"} {
		if strings.Contains(string(raw), bad) {
			t.Fatal(string(raw))
		}
	}
	d, ok := parseManifest("package.json", `{"scripts":{"token":"private"},"dependencies":{"util":"https://private@example/repo"}}`)
	if !ok || len(d) != 1 || d[0].value != "" {
		t.Fatal(d)
	}
}

func TestActionInputDefaultChangeAndRemoval(t *testing.T) {
	old, _ := parseManifest("action.yml", "inputs:\n  publish:\n    default: 'true'\n  mode:\n    default: private\n")
	next, _ := parseManifest("action.yml", "inputs:\n  publish:\n    default: 'false'\n")
	got := compare("actions/report/action.yml", "base", "head", old, next)
	if len(got) != 2 || got[0].Summary() != "report input publish · true → false" || got[1].SHA != "base" || got[1].Before != "" {
		t.Fatal(got)
	}
}

func TestJSONShapeAndGroupedExports(t *testing.T) {
	h := []diffparse.Hunk{{Lines: []diffparse.Line{
		{Kind: diffparse.KindDel, OldLine: 6, Text: " Code string `json:\"code\"`"},
		{Kind: diffparse.KindAdd, NewLine: 6, Text: " Code int `json:\"code\"`"},
		{Kind: diffparse.KindAdd, NewLine: 7, Text: " Details []Entry `json:\"details,omitempty\"`"},
		{Kind: diffparse.KindAdd, NewLine: 8, Text: " private string `json:\"secret\"`"},
		{Kind: diffparse.KindAdd, NewLine: 9, Text: "func First() {}"},
		{Kind: diffparse.KindAdd, NewLine: 10, Text: "func Second() {}"},
	}}}
	got := Reconcile(Diff("api.go", "base", "head", h))
	if len(got) != 4 || got[0].Summary() != "JSON field code · string → int" || got[1].Name != "details" || len(Select(got, 5)) != 3 {
		t.Fatal(got)
	}
}
