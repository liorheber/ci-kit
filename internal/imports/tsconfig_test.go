package imports

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestResolverTSConfigPathsAndBaseURL(t *testing.T) {
	root := t.TempDir()
	tsconfig := `{
  // JSONC line comment
  "compilerOptions": {
    "baseUrl": ".",
    /* block comment */
    "paths": {
      "@/*": ["src/*"],
      "@ui/*": ["src/components/ui/*"],
      "tokens": ["src/styles/tokens.ts"],
    },
  },
}
`
	if err := os.WriteFile(filepath.Join(root, "tsconfig.json"), []byte(tsconfig), 0o644); err != nil {
		t.Fatal(err)
	}

	r := NewResolver(root)

	cases := []struct {
		from   string
		spec   string
		want   []string
		isLoc  bool
	}{
		{"src/pages/Home.tsx", "./Header", []string{"src/pages/Header"}, true},
		{"src/pages/Home.tsx", "@/components/Button", []string{"src/components/Button"}, true},
		{"src/pages/Home.tsx", "@ui/Modal", []string{"src/components/ui/Modal"}, true},
		{"src/pages/Home.tsx", "tokens", []string{"src/styles/tokens.ts"}, true},
		{"src/pages/Home.tsx", "src/utils/format", []string{"src/utils/format"}, true},
	}
	for _, tc := range cases {
		got, isLoc := r.Resolve(tc.from, tc.spec)
		if isLoc != tc.isLoc || !reflect.DeepEqual(got, tc.want) {
			t.Errorf("Resolve(%q, %q) = (%#v, %v), want (%#v, %v)", tc.from, tc.spec, got, isLoc, tc.want, tc.isLoc)
		}
	}
}

func TestResolverJSConfigAndExtends(t *testing.T) {
	root := t.TempDir()
	base := `{
  "compilerOptions": {
    "baseUrl": "./src",
    "paths": {
      "@shared/*": ["shared/*"]
    }
  }
}`
	child := `{
  "extends": "./jsconfig.base",
  "compilerOptions": {
    "paths": {
      "@app/*": ["app/*"]
    }
  }
}`
	if err := os.WriteFile(filepath.Join(root, "jsconfig.base.json"), []byte(base), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "jsconfig.json"), []byte(child), 0o644); err != nil {
		t.Fatal(err)
	}

	r := NewResolver(root)
	gotShared, loc1 := r.Resolve("src/pages/A.js", "@shared/Button")
	if !loc1 || !reflect.DeepEqual(gotShared, []string{"src/shared/Button"}) {
		t.Fatalf("inherited @shared alias = (%#v, %v)", gotShared, loc1)
	}
	gotApp, loc2 := r.Resolve("src/pages/A.js", "@app/Nav")
	if !loc2 || !reflect.DeepEqual(gotApp, []string{"src/app/Nav"}) {
		t.Fatalf("child @app alias = (%#v, %v)", gotApp, loc2)
	}
	gotBase, loc3 := r.Resolve("src/pages/A.js", "utils/date")
	if !loc3 || !reflect.DeepEqual(gotBase, []string{"src/utils/date"}) {
		t.Fatalf("inherited baseUrl = (%#v, %v)", gotBase, loc3)
	}
}

func TestResolverNoConfigDistinguishesBareSpecifiers(t *testing.T) {
	root := t.TempDir()
	r := NewResolver(root)

	gotRel, locRel := r.Resolve("src/pages/Home.tsx", "../components/Button")
	if !locRel || !reflect.DeepEqual(gotRel, []string{"src/components/Button"}) {
		t.Fatalf("relative = (%#v, %v)", gotRel, locRel)
	}

	gotBare, locBare := r.Resolve("src/pages/Home.tsx", "react")
	if locBare || !reflect.DeepEqual(gotBare, []string{"react"}) {
		t.Fatalf("bare = (%#v, %v)", gotBare, locBare)
	}
}
