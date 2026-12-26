package githubx

import "testing"

func TestFormatAnnotation(t *testing.T) {
	got := FormatAnnotation("error", "src/ui/Button.tsx", 1, "[no-moment] Use a maintained date library")
	want := "::error file=src/ui/Button.tsx,line=1::[no-moment] Use a maintained date library"
	if got != want {
		t.Fatalf("got %q", got)
	}
	warn := FormatAnnotation("warning", "README.md", 0, "docs")
	if warn != "::warning file=README.md::docs" {
		t.Fatalf("warn=%q", warn)
	}
}
