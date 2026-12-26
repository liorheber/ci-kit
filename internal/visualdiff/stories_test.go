package visualdiff

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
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

func TestSelectTargetsEmptyStoriesPreservesMappingRules(t *testing.T) {
	root := t.TempDir()
	mustWrite(t, filepath.Join(root, "src/ui/Button.tsx"), "export function Button() { return null }\n")

	got := SelectTargets(SelectOptions{
		ChangedFiles: []string{"tokens/theme.css"},
		UIGlobs:      []string{"**/*.css"},
		Stories:      nil,
		RepoRoot:     root,
		Mapping: config.VisualConfig{Stories: []config.VisualMapping{{
			Files: []string{"tokens/theme.css"},
			IDs:   []string{"button--primary", "card--*"},
			Paths: []string{"/pricing"},
		}}},
	})
	if len(got) != 2 {
		t.Fatalf("expected 2 targets, got %#v", got)
	}
	if got[0].ID != "button--primary" || got[1].ID != "url:/pricing" || got[1].URLPath != "/pricing" {
		t.Fatalf("unexpected targets: %#v", got)
	}
}

func TestSelectTargetsEmptyChangedFiles(t *testing.T) {
	root := t.TempDir()
	mustWrite(t, filepath.Join(root, "src/ui/Button.tsx"), "export function Button() { return null }\n")

	stories := []StoryTarget{
		{ID: "button--primary", Title: "Button", Name: "Primary", ImportPath: "src/ui/Button.stories.tsx"},
	}
	got := SelectTargets(SelectOptions{
		ChangedFiles: nil,
		UIGlobs:      []string{"**/*.tsx"},
		Stories:      stories,
		RepoRoot:     root,
	})
	if len(got) != 0 {
		t.Fatalf("expected 0 targets, got %#v", got)
	}
	if affected := affectedFiles(root, nil); len(affected) != 0 {
		t.Fatalf("expected empty affected map, got %#v", affected)
	}
}

func TestSelectTargetsBarrelDirectoryImport(t *testing.T) {
	root := t.TempDir()
	mustWrite(t, filepath.Join(root, "src/shared/index.tsx"), "export const Widget = () => null\n")
	mustWrite(t, filepath.Join(root, "src/pages/Dashboard.stories.tsx"), "import { Widget } from '../shared'\nexport default { title: 'Dashboard' }\n")
	mustWrite(t, filepath.Join(root, "src/pages/Settings.stories.tsx"), "export default { title: 'Settings' }\n")

	stories := []StoryTarget{
		{ID: "dashboard--default", Title: "Dashboard", Name: "Default", ImportPath: "src/pages/Dashboard.stories.tsx"},
		{ID: "settings--default", Title: "Settings", Name: "Default", ImportPath: "src/pages/Settings.stories.tsx"},
	}
	got := SelectTargets(SelectOptions{
		ChangedFiles: []string{"src/shared/index.tsx"},
		UIGlobs:      []string{"**/*.tsx"},
		Stories:      stories,
		RepoRoot:     root,
	})
	if len(got) != 1 || got[0].ID != "dashboard--default" {
		t.Fatalf("expected barrel import to select dashboard--default, got %#v", got)
	}
}

func TestSelectTargetsExplicitExtensionImport(t *testing.T) {
	root := t.TempDir()
	mustWrite(t, filepath.Join(root, "src/tokens/colors.ts"), "export const primary = '#000'\n")
	mustWrite(t, filepath.Join(root, "src/pages/Header.stories.tsx"), "import { primary } from '../tokens/colors.ts'\nexport default { title: 'Header', color: primary }\n")
	mustWrite(t, filepath.Join(root, "src/pages/Footer.stories.tsx"), "export default { title: 'Footer' }\n")

	stories := []StoryTarget{
		{ID: "header--default", Title: "Header", Name: "Default", ImportPath: "src/pages/Header.stories.tsx"},
		{ID: "footer--default", Title: "Footer", Name: "Default", ImportPath: "src/pages/Footer.stories.tsx"},
	}
	got := SelectTargets(SelectOptions{
		ChangedFiles: []string{"src/tokens/colors.ts"},
		UIGlobs:      []string{"**/*.tsx"},
		Stories:      stories,
		RepoRoot:     root,
	})
	if len(got) != 1 || got[0].ID != "header--default" {
		t.Fatalf("expected explicit extension import to select header--default, got %#v", got)
	}
}

func TestSelectTargetsCSSImport(t *testing.T) {
	root := t.TempDir()
	mustWrite(t, filepath.Join(root, "src/styles/reset.css"), "body { margin: 0; }\n")
	mustWrite(t, filepath.Join(root, "src/pages/Modal.stories.tsx"), "import '../styles/reset.css'\nexport default { title: 'Modal' }\n")
	mustWrite(t, filepath.Join(root, "src/pages/Toast.stories.tsx"), "export default { title: 'Toast' }\n")

	stories := []StoryTarget{
		{ID: "modal--default", Title: "Modal", Name: "Default", ImportPath: "src/pages/Modal.stories.tsx"},
		{ID: "toast--default", Title: "Toast", Name: "Default", ImportPath: "src/pages/Toast.stories.tsx"},
	}
	got := SelectTargets(SelectOptions{
		ChangedFiles: []string{"src/styles/reset.css"},
		UIGlobs:      []string{"**/*.tsx", "**/*.css"},
		Stories:      stories,
		RepoRoot:     root,
	})
	if len(got) != 1 || got[0].ID != "modal--default" {
		t.Fatalf("expected .css import to select modal--default, got %#v", got)
	}
}

func TestBuildImportGraphSkippedDirImportFallsBackToRawSpecifier(t *testing.T) {
	root := t.TempDir()
	mustWrite(t, filepath.Join(root, "node_modules/pkg/index.js"), "export const x = 1\n")
	mustWrite(t, filepath.Join(root, "src/App.tsx"), "import { x } from '../node_modules/pkg/index.js'\nexport const App = () => x\n")

	g := buildImportGraph(root)
	deps := g.forward["src/App.tsx"]
	if len(deps) != 1 || deps[0] != "node_modules/pkg/index.js" {
		t.Fatalf("expected raw specifier fallback for skipped dir import, got %#v", deps)
	}
}

func BenchmarkSelectTargets(b *testing.B) {
	root := b.TempDir()
	const fileCount = 1000
	stories := make([]StoryTarget, 0, fileCount/10)
	for i := 0; i < fileCount; i++ {
		var sb strings.Builder
		if i > 0 {
			fmt.Fprintf(&sb, "import { Comp%d } from './Comp%d.tsx'\n", i-1, i-1)
		}
		fmt.Fprintf(&sb, "import './missing_%d'\n", i)
		fmt.Fprintf(&sb, "import 'pkg-%d'\n", i)
		fmt.Fprintf(&sb, "export function Comp%d() { return null }\n", i)
		rel := fmt.Sprintf("src/components/Comp%d.tsx", i)
		if err := os.MkdirAll(filepath.Join(root, "src/components"), 0o755); err != nil {
			b.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, rel), []byte(sb.String()), 0o644); err != nil {
			b.Fatal(err)
		}
		if i%10 == 0 {
			stories = append(stories, StoryTarget{
				ID:         fmt.Sprintf("comp-%d--default", i),
				Title:      fmt.Sprintf("Comp%d", i),
				Name:       "Default",
				ImportPath: rel,
				URLPath:    fmt.Sprintf("/iframe.html?id=comp-%d--default", i),
			})
		}
	}

	b.Run("1000Files", func(b *testing.B) {
		opt := SelectOptions{
			ChangedFiles: []string{"src/components/Comp0.tsx"},
			UIGlobs:      []string{"**/*.tsx"},
			Stories:      stories,
			RepoRoot:     root,
		}
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			_ = SelectTargets(opt)
		}
	})

	b.Run("EmptyStories", func(b *testing.B) {
		opt := SelectOptions{
			ChangedFiles: []string{"src/components/Comp0.tsx"},
			UIGlobs:      []string{"**/*.tsx"},
			Stories:      nil,
			RepoRoot:     root,
		}
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			_ = SelectTargets(opt)
		}
	})

	b.Run("EmptyChangedFiles", func(b *testing.B) {
		opt := SelectOptions{
			ChangedFiles: nil,
			UIGlobs:      []string{"**/*.tsx"},
			Stories:      stories,
			RepoRoot:     root,
		}
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			_ = SelectTargets(opt)
		}
	})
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
