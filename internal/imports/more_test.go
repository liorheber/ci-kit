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
