package visualdiff

import (
	"strings"
	"testing"
)

func TestMarkdownReport(t *testing.T) {
	md := Markdown(Report{
		Results:        []TargetResult{{ID: "button--primary", Status: "fail", DiffPixels: 12, MismatchRatio: 0.01}},
		Failures:       1,
		ChangedUIFiles: []string{"src/ui/Button.tsx"},
	})
	if !strings.Contains(md, "Visual diff") || !strings.Contains(md, "button--primary") {
		t.Fatalf("md=%s", md)
	}
	if FindStoryIndex("storybook-static")[0] == "" {
		t.Fatal("index")
	}
}
