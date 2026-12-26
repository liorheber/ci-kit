package imports

import "testing"

func TestHelpersAndComments(t *testing.T) {
	if !IsCodeFile("a.tsx") || IsCodeFile("a.md") {
		t.Fatal("code file")
	}
	if !IsStoryFile("Button.stories.tsx") {
		t.Fatal("story")
	}
	src := "/* import hidden from 'x' */\nimport { Button } from './Button'\nexport function Session() {}\n"
	refs := Extract("src/ui/Button.stories.tsx", src)
	if len(refs) != 1 || refs[0].Specifier != "./Button" {
		t.Fatalf("refs=%#v", refs)
	}
	ids := Identifiers(src)
	if len(ids) == 0 {
		t.Fatal("identifiers")
	}
	goRefs := Extract("main.go", "package main\nimport \"fmt\"\n")
	if len(goRefs) == 0 {
		t.Fatal("go imports")
	}
}

func TestGoImportLocationUsesPhysicalLine(t *testing.T) {
	refs := Extract("main.go", "package main\n//line other.go:200\nimport a \"example.com/lib\"\n")
	if len(refs) != 1 || refs[0].Line != 3 {
		t.Fatalf("physical import location: %+v", refs)
	}
}
