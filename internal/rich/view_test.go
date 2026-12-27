package rich

import (
	"encoding/xml"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestSafePortableReport(t *testing.T) {
	dir := t.TempDir()
	summary := filepath.Join(dir, "summary")
	t.Setenv("GITHUB_STEP_SUMMARY", summary)
	t.Setenv("GITHUB_EVENT_PATH", "")
	t.Setenv("GITHUB_OUTPUT", filepath.Join(dir, "outputs"))
	attack := "</title><script>bad</script>\x00\n| ` @org\u202e"
	v := View{Name: "lint", Title: "Lint", Status: "Failed", Tone: Danger, Metrics: [3]string{"1 error", "0 warnings", "2 rules"}, Columns: [3]string{"Rule", "Location", "Status"}, Rows: []Row{{{Label: attack, Detail: attack}, {Label: strings.Repeat("漢", 2000)}, {Label: "Failed"}}}}
	body := "### Lint\n\nKeep the evidence.\n"
	o := Options{Dir: "test", Summary: true, Publish: true}
	block, err := o.Write(dir, "", "", v, body)
	if err != nil || strings.Contains(block, "<picture>") || !strings.Contains(block, "| Rule | Location | Status |") {
		t.Fatal(block, err)
	}
	read := func(name string) string {
		raw, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	for _, night := range []bool{true, false} {
		theme := "light"
		if night {
			theme = "dark"
		}
		data := read("test/lint." + theme + ".svg")
		if data != v.svg(night) || len(data) > 10000 || !utf8.ValidString(data) || xml.Unmarshal([]byte(data), new(any)) != nil {
			t.Fatal("not valid bounded deterministic SVG", data)
		}
		for _, bad := range []string{"<script>", "\x00", "\u202e", "%!", "https://"} {
			if strings.Contains(data, bad) {
				t.Error(bad)
			}
		}
	}
	if read("outputs") != "report-images=fallback\n" {
		t.Fatal("missing publication status")
	}
	if v.svg(true) == v.svg(false) {
		t.Error("identical themes")
	}
	md := read("test/lint.md")
	if !strings.Contains(md, `srcset="./lint.dark.svg"`) || !strings.Contains(md, `src="./lint.light.svg"`) || !strings.Contains(md, "Keep the evidence.") || !strings.Contains(read("summary"), block) {
		t.Fatal(md)
	}
	if _, err := o.Write(dir, "", "", v, body); err != nil || strings.Count(read("summary"), "Keep the evidence.") != 2 {
		t.Fatal(err)
	}
}

func TestOutputErrors(t *testing.T) {
	t.Setenv("GITHUB_STEP_SUMMARY", "")
	if (Options{Publish: true}).Validate(false) == nil || (Options{Summary: true}).Validate(false) == nil {
		t.Fatal("missing prerequisite accepted")
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "taken"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := (Options{Dir: "taken"}).Write(dir, "", "", View{Name: "lint"}, ""); err == nil {
		t.Fatal("ignored local export failure")
	}
}
