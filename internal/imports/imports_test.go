package imports

import (
	"reflect"
	"testing"
)

func TestExtractTSImports(t *testing.T) {
	src := "import { Button } from './Button'\nconst x = require('./x')\n"
	refs := Extract("src/ui/Button.stories.tsx", src)
	if len(refs) < 2 {
		t.Fatalf("refs=%#v", refs)
	}
	if Resolve("src/ui/Button.stories.tsx", "./Button") != "src/ui/Button" {
		t.Fatalf("resolve=%s", Resolve("src/ui/Button.stories.tsx", "./Button"))
	}
}

func TestExtractMultiLineESAndTSImports(t *testing.T) {
	src := `import {
  Button,
  Card,
} from './components/ui'

import type {
  Theme,
  Palette,
} from './tokens/theme'

import DefaultWidget, {
  WidgetHeader,
} from './widgets/Widget'

export {
  Button,
  Card as UICard,
} from './components/ui'

export type {
  Theme,
} from './tokens/theme'

import './styles/global.scss'
`
	refs := Extract("src/pages/Home.tsx", src)
	want := []Ref{
		{Specifier: "./components/ui", Line: 1, Kind: "import"},
		{Specifier: "./tokens/theme", Line: 6, Kind: "import"},
		{Specifier: "./widgets/Widget", Line: 11, Kind: "import"},
		{Specifier: "./styles/global.scss", Line: 24, Kind: "import"},
		{Specifier: "./components/ui", Line: 15, Kind: "export"},
		{Specifier: "./tokens/theme", Line: 20, Kind: "export"},
	}
	if !reflect.DeepEqual(refs, want) {
		t.Fatalf("Extract multi-line TS:\n got: %#v\nwant: %#v", refs, want)
	}
}

func TestExtractGoImportsAST(t *testing.T) {
	src := `package sample

import (
	"fmt"
	alias "github.com/acme/repo/internal/db"
	_ "github.com/acme/repo/internal/initpkg"
	. "github.com/acme/repo/internal/dotpkg"
	` + "`github.com/acme/repo/internal/rawpkg`" + `
)

var notImports = []string{
	"github.com/acme/repo/internal/fake",
	"src/db/client",
	` + "`github.com/acme/repo/internal/rawfake`" + `,
}

func use() {
	_ = fmt.Sprint(alias.Name, notImports)
}
`
	refs := Extract("internal/sample/sample.go", src)
	want := []Ref{
		{Specifier: "fmt", Line: 4, Kind: "import"},
		{Specifier: "github.com/acme/repo/internal/db", Line: 5, Kind: "import"},
		{Specifier: "github.com/acme/repo/internal/initpkg", Line: 6, Kind: "import"},
		{Specifier: "github.com/acme/repo/internal/dotpkg", Line: 7, Kind: "import"},
		{Specifier: "github.com/acme/repo/internal/rawpkg", Line: 8, Kind: "import"},
	}
	if !reflect.DeepEqual(refs, want) {
		t.Fatalf("Extract Go AST:\n got: %#v\nwant: %#v", refs, want)
	}
}

func TestExtractGoStringSliceZeroFalseMatches(t *testing.T) {
	src := `package sample

var allowedPaths = []string{
	"internal/db/client",
	"github.com/acme/forbidden",
}
`
	refs := Extract("internal/sample/strings.go", src)
	if len(refs) != 0 {
		t.Fatalf("expected zero imports for Go string slice, got %#v", refs)
	}
}

func TestStylesheetCodeFilesAndExtraction(t *testing.T) {
	for _, f := range []string{"a.css", "a.scss", "a.less"} {
		if !IsCodeFile(f) {
			t.Fatalf("expected IsCodeFile(%q) to be true", f)
		}
	}
	src := `/* @import './commented.scss'; */
@use './tokens';
@forward './mixins';
@import url('./reset.css');
`
	refs := Extract("src/styles/main.scss", src)
	want := []Ref{
		{Specifier: "./tokens", Line: 2, Kind: "import"},
		{Specifier: "./mixins", Line: 3, Kind: "import"},
		{Specifier: "./reset.css", Line: 4, Kind: "import"},
	}
	if !reflect.DeepEqual(refs, want) {
		t.Fatalf("Extract stylesheet:\n got: %#v\nwant: %#v", refs, want)
	}
}
