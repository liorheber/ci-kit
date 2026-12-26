package githubx

import (
	"strings"
	"testing"
)

func TestEscapeInlineCode(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{name: "plain", in: "src/ui/Button.tsx", want: "`src/ui/Button.tsx`"},
		{name: "empty", in: "", want: "``"},
		{name: "single backtick inside", in: "src/a`[file-link](#marker)`b.txt", want: "`` src/a`[file-link](#marker)`b.txt ``"},
		{name: "double backtick inside", in: "a``b", want: "``` a``b ```"},
		{name: "leading and trailing backticks", in: "`foo`", want: "`` `foo` ``"},
		{name: "leading and trailing spaces", in: " foo ", want: "`  foo  `"},
		{name: "newlines collapsed", in: "branch\nname\r\nhere", want: "`branch name here`"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := EscapeInlineCode(tc.in); got != tc.want {
				t.Fatalf("EscapeInlineCode(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

func TestEscapeInlineCodeTableCell(t *testing.T) {
	got := EscapeInlineCodeTableCell("a|b`c\nd")
	want := "`` a\\|b`c d ``"
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestEscapeTableCell(t *testing.T) {
	in := "bad | msg\n<details>x</details> [link](https://example.invalid) `code` *b* _i_ @everyone"
	got := EscapeTableCell(in)
	for _, forbidden := range []string{"\n", "<details>", "[link](https://example.invalid)", "@everyone"} {
		if strings.Contains(got, forbidden) {
			t.Fatalf("EscapeTableCell left forbidden substring %q in %q", forbidden, got)
		}
	}
	if !strings.Contains(got, `\|`) {
		t.Fatalf("expected escaped pipe in %q", got)
	}
	if !strings.Contains(got, `&lt;details&gt;`) {
		t.Fatalf("expected escaped HTML in %q", got)
	}
	if !strings.Contains(got, `\[link\](https://example.invalid)`) {
		t.Fatalf("expected escaped link brackets in %q", got)
	}
	if !strings.Contains(got, "\\`code\\`") {
		t.Fatalf("expected escaped backticks in %q", got)
	}
}

func TestEscapeMarkdownTextAndInline(t *testing.T) {
	in := "# Fake heading\n/approve\n- Fake bullet\n1. Fake item\n> Fake quote\n[spoofed link](https://example.invalid) <details><summary>marker</summary></details> @org/security"
	got := EscapeMarkdownText(in)

	for _, forbidden := range []string{
		"[spoofed link](https://example.invalid)",
		"<details><summary>marker</summary></details>",
		"@org/security",
	} {
		if strings.Contains(got, forbidden) {
			t.Fatalf("EscapeMarkdownText left forbidden substring %q in:\n%s", forbidden, got)
		}
	}
	for _, wantLine := range []string{
		`\# Fake heading`,
		`\/approve`,
		`\- Fake bullet`,
		`1\. Fake item`,
		`&gt; Fake quote`,
	} {
		if !strings.Contains(got, wantLine) {
			t.Fatalf("expected %q in:\n%s", wantLine, got)
		}
	}

	// Normal prose stays readable.
	normal := "Fixes #42\n\nSessions were not expiring."
	if gotNormal := EscapeMarkdownText(normal); gotNormal != normal {
		t.Fatalf("normal prose altered: got %q, want %q", gotNormal, normal)
	}

	// Inline collapses newlines.
	inline := EscapeMarkdownInline("line1\n# heading\r\n/merge")
	if strings.Contains(inline, "\n") || strings.Contains(inline, "\r") {
		t.Fatalf("EscapeMarkdownInline kept newline: %q", inline)
	}
}

func TestWrapStickyPreservesMarker(t *testing.T) {
	body := EscapeMarkdownText("<!-- fake -->\n[link](https://example.invalid)")
	sticky := WrapSticky("pr-brief", body)
	if !strings.HasPrefix(sticky, "<!-- ci-kit:pr-brief -->\n") {
		t.Fatalf("sticky marker missing: %q", sticky)
	}
	if strings.Contains(sticky, "<!-- fake -->") {
		t.Fatalf("untrusted HTML comment not escaped: %q", sticky)
	}
}
