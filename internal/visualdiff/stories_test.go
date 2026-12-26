package visualdiff

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/liorheber/ci-kit/internal/config"
)

func TestSelectTargetsScopesToChangedStory(t *testing.T) {
	root := t.TempDir()
	mustWrite(t, filepath.Join(root, "src/ui/Button.tsx"), "export function Button() { return null }\n")
	mustWrite(t, filepath.Join(root, "src/ui/Button.stories.tsx"), "import { Button } from './Button'\nexport default { title: 'Button' }\n")
	mustWrite(t, filepath.Join(root, "src/ui/Card.tsx"), "export function Card() { return null }\n")
	mustWrite(t, filepath.Join(root, "src/ui/Card.stories.tsx"), "import { Card } from './Card'\nexport default { title: 'Card' }\n")

	stories := []StoryTarget{
		{ID: "button--primary", Title: "Button", Name: "Primary", ImportPath: "src/ui/Button.stories.tsx", URLPath: "/iframe.html?id=button--primary"},
		{ID: "card--default", Title: "Card", Name: "Default", ImportPath: "src/ui/Card.stories.tsx", URLPath: "/iframe.html?id=card--default"},
	}
	got := SelectTargets(SelectOptions{
		ChangedFiles: []string{"src/ui/Button.tsx"},
		UIGlobs:      []string{"**/*.tsx"},
		Stories:      stories,
		RepoRoot:     root,
	})
	if len(got) != 1 || got[0].ID != "button--primary" {
		t.Fatalf("scoped stories=%#v", got)
	}

	all := SelectTargets(SelectOptions{Stories: stories, All: true})
	if len(all) != 2 {
		t.Fatalf("--all selected %d", len(all))
	}
}

func TestMappingRuleSelectsIDs(t *testing.T) {
	stories := []StoryTarget{
		{ID: "button--primary", Title: "Button", ImportPath: "src/ui/Button.stories.tsx"},
		{ID: "card--default", Title: "Card", ImportPath: "src/ui/Card.stories.tsx"},
	}
	got := SelectTargets(SelectOptions{
		ChangedFiles: []string{"tokens/theme.css"},
		UIGlobs:      []string{"**/*.css"},
		Stories:      stories,
		Mapping: config.VisualConfig{Stories: []config.VisualMapping{{
			Files: []string{"tokens/theme.css"},
			IDs:   []string{"button--*"},
		}}},
	})
	if len(got) != 1 || got[0].ID != "button--primary" {
		t.Fatalf("mapping selected %#v", got)
	}
}

func mustWrite(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}
