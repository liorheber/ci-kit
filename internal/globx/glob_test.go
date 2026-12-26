package globx

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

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

func TestBraceExpansionEdgeCases(t *testing.T) {
	cases := []struct {
		name          string
		path, pattern string
		want          bool
	}{
		{"whitespace trimmed", "src/a.tsx", "**/*.{ ts , tsx , js }", true},
		{"whitespace trimmed miss", "src/a.css", "**/*.{ ts , tsx , js }", false},
		{"empty alternative present", "abc", "a{b,}c", true},
		{"empty alternative omitted", "ac", "a{b,}c", true},
		{"wildcards in branches double star", "src/deep/nested/file.ts", "{src/**,lib/*}", true},
		{"wildcards in branches single star", "lib/util.ts", "{src/**,lib/*}", true},
		{"wildcards in branches single star no subdir", "lib/sub/util.ts", "{src/**,lib/*}", false},
		{"wildcards in branches miss", "cmd/main.go", "{src/**,lib/*}", false},
		{"double star slash in branch", "src/a/b/foo.ts", "{src/**/foo.ts, lib/*.ts}", true},
		{"double star slash in branch root", "src/foo.ts", "{src/**/foo.ts, lib/*.ts}", true},
		{"double star before brace", "a.ts", "**/{a,b}.ts", true},
		{"double star before brace nested", "x/y/b.ts", "**/{a,b}.ts", true},
		{"nested braces first", "src/a.ts", "src/{a,{b,c}}.ts", true},
		{"nested braces inner", "src/c.ts", "src/{a,{b,c}}.ts", true},
		{"nested braces miss", "src/d.ts", "src/{a,{b,c}}.ts", false},
		{"single item brace literal match", "{foo}", "{foo}", true},
		{"single item brace literal miss", "foo", "{foo}", false},
		{"empty braces literal match", "{}", "{}", true},
		{"unclosed brace literal match", "src/{a,b", "src/{a,b", true},
		{"unclosed brace literal miss", "src/a", "src/{a,b", false},
		{"stray closing brace literal", "src/a}b", "src/a}b", true},
		{"single item outer with inner alternation", "{foob}", "{foo{a,b}}", true},
		{"single item inside alternation", "{b}", "{a,{b},c}", true},
		{"regex metacharacters escaped", "b+c.ts", "{a.ts,b+c.ts}", true},
		{"regex pipe escaped inside brace", "a|b", "{a|b,c}", true},
		{"regex pipe does not split", "a", "{a|b,c}", false},
		{"leading dot slash normalized", "src/a.ts", "./src/{a,b}.ts", true},
		{"windows backslash normalized", "src/b.ts", `src\{a,b}.ts`, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := Match(tc.path, tc.pattern); got != tc.want {
				t.Errorf("Match(%q, %q) = %v, want %v", tc.path, tc.pattern, got, tc.want)
			}
		})
	}
}

func TestRepeatedBraceGroupsLinearTime(t *testing.T) {
	for _, count := range []int{22, 30} {
		pattern := strings.Repeat("{a,b}", count)
		matching := strings.Repeat("ab", count/2)
		nonMatching := strings.Repeat("a", count-1) + "c"

		start := time.Now()
		if !Match(matching, pattern) {
			t.Fatalf("expected %d-group pattern to match %q", count, matching)
		}
		if Match(nonMatching, pattern) {
			t.Fatalf("did not expect %d-group pattern to match %q", count, nonMatching)
		}
		elapsed := time.Since(start)
		if elapsed > 200*time.Millisecond {
			t.Fatalf("%d repeated brace groups took %v, expected linear-time execution", count, elapsed)
		}
	}
}

func TestPatternComplexityLimits(t *testing.T) {
	// Pattern exceeding maxPatternLen fails safely without panicking.
	oversized := strings.Repeat("a", maxPatternLen+1)
	if Match(oversized, oversized) {
		t.Fatal("expected oversized pattern to return false")
	}

	// Brace nesting exceeding maxBraceDepth fails safely without panicking.
	deep := "x"
	for i := 0; i <= maxBraceDepth; i++ {
		deep = "{" + deep + ",y}"
	}
	if Match("x", deep) {
		t.Fatal("expected pattern exceeding maxBraceDepth to return false")
	}

	// Brace nesting at exactly maxBraceDepth still succeeds.
	atLimit := "x"
	for i := 0; i < maxBraceDepth; i++ {
		atLimit = "{" + atLimit + ",y}"
	}
	if !Match("x", atLimit) {
		t.Fatal("expected pattern at maxBraceDepth to match")
	}

	// Many unclosed braces should remain literal and fast.
	unclosed := strings.Repeat("{", 500) + "a"
	if !Match(unclosed, unclosed) {
		t.Fatal("expected unclosed braces to match literally")
	}
}

func TestCacheSizeBounded(t *testing.T) {
	for i := 0; i < maxCacheEntries+250; i++ {
		pat := fmt.Sprintf("dir/%d/*.{ts,tsx}", i)
		if !Match(fmt.Sprintf("dir/%d/file.ts", i), pat) {
			t.Fatalf("expected match for pattern %q", pat)
		}
	}
	if got := cache.len(); got > maxCacheEntries {
		t.Fatalf("cache size %d exceeded maxCacheEntries %d", got, maxCacheEntries)
	}
}

func TestParseList(t *testing.T) {
	cases := []struct {
		name     string
		input    string
		fallback []string
		want     []string
	}{
		{
			name:  "simple comma list",
			input: "**/*.tsx, **/*.css",
			want:  []string{"**/*.tsx", "**/*.css"},
		},
		{
			name:  "single brace glob",
			input: "**/*.{tsx,jsx}",
			want:  []string{"**/*.{tsx,jsx}"},
		},
		{
			name:  "multiple globs with braces",
			input: "**/*.{tsx,jsx}, **/*.{css,scss}",
			want:  []string{"**/*.{tsx,jsx}", "**/*.{css,scss}"},
		},
		{
			name:  "nested braces",
			input: "src/{a,{b,c}}.ts, lib/*.css",
			want:  []string{"src/{a,{b,c}}.ts", "lib/*.css"},
		},
		{
			name:  "newline separated with braces",
			input: "**/*.{tsx,jsx}\n**/*.css",
			want:  []string{"**/*.{tsx,jsx}", "**/*.css"},
		},
		{
			name:  "unclosed brace on line does not eat next line",
			input: "src/{a,b\nlib/*.css, app/*.tsx",
			want:  []string{"src/{a,b", "lib/*.css", "app/*.tsx"},
		},
		{
			name:  "extra closing brace does not go negative",
			input: "a}b, c",
			want:  []string{"a}b", "c"},
		},
		{
			name:     "empty falls back",
			input:    " , \n ",
			fallback: []string{"**/*.tsx"},
			want:     []string{"**/*.tsx"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := ParseList(tc.input, tc.fallback)
			if len(got) != len(tc.want) {
				t.Fatalf("ParseList(%q) = %#v, want %#v", tc.input, got, tc.want)
			}
			for i := range tc.want {
				if got[i] != tc.want[i] {
					t.Fatalf("ParseList(%q)[%d] = %q, want %q (all=%#v)", tc.input, i, got[i], tc.want[i], got)
				}
			}
		})
	}
}
