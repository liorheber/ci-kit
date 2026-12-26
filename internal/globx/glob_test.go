package globx

import "testing"

func TestMatchStarAndDoubleStar(t *testing.T) {
	cases := []struct {
		path, pattern string
		want          bool
	}{
		{"src/ui/Button.tsx", "**/*.tsx", true},
		{"Button.tsx", "**/*.tsx", true},
		{"src/ui/Button.ts", "**/*.tsx", false},
		{"src/ui/Button.tsx", "src/ui/**", true},
		{"src/db/conn.ts", "src/ui/**", false},
		{"actions/jev-lint/action.yml", "actions/*/action.yml", true},
		{".github/workflows/ci.yml", ".github/**", true},
	}
	for _, tc := range cases {
		if got := Match(tc.path, tc.pattern); got != tc.want {
			t.Errorf("Match(%q, %q)=%v want %v", tc.path, tc.pattern, got, tc.want)
		}
	}
}

func TestBraceExpansion(t *testing.T) {
	if !Match("src/a.ts", "**/*.{ts,tsx,js,jsx}") {
		t.Fatal("expected brace glob to match .ts")
	}
	if Match("src/a.css", "**/*.{ts,tsx,js,jsx}") {
		t.Fatal("did not expect .css to match")
	}
}

func TestParseList(t *testing.T) {
	got := ParseList("**/*.tsx, **/*.css", nil)
	if len(got) != 2 || got[0] != "**/*.tsx" || got[1] != "**/*.css" {
		t.Fatalf("unexpected parse: %#v", got)
	}
}
