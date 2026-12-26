package visualdiff

import (
	"encoding/json"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/liorheber/ci-kit/internal/config"
	"github.com/liorheber/ci-kit/internal/globx"
	"github.com/liorheber/ci-kit/internal/imports"
)

type StoryTarget struct {
	ID         string `json:"id"`
	Title      string `json:"title"`
	Name       string `json:"name"`
	ImportPath string `json:"import_path,omitempty"`
	URLPath    string `json:"url_path"`
}

type storybookEntry struct {
	Type       string `json:"type"`
	ID         string `json:"id"`
	Title      string `json:"title"`
	Name       string `json:"name"`
	ImportPath string `json:"importPath"`
}

type storybookIndex struct {
	Entries map[string]storybookEntry `json:"entries"`
	Stories map[string]storybookEntry `json:"stories"`
}

func LoadStorybookIndex(indexPath string) ([]StoryTarget, error) {
	raw, err := os.ReadFile(indexPath)
	if err != nil {
		return nil, err
	}
	return ParseStorybookIndex(raw)
}

func ParseStorybookIndex(raw []byte) ([]StoryTarget, error) {
	var idx storybookIndex
	if err := json.Unmarshal(raw, &idx); err != nil {
		return nil, err
	}
	entries := idx.Entries
	if len(entries) == 0 {
		entries = idx.Stories
	}
	var targets []StoryTarget
	for key, entry := range entries {
		if entry.Type != "" && entry.Type != "story" {
			continue
		}
		id := entry.ID
		if id == "" {
			id = key
		}
		title := entry.Title
		if title == "" {
			title = id
		}
		name := entry.Name
		if name == "" {
			name = id
		}
		importPath := ""
		if entry.ImportPath != "" {
			importPath = globx.Normalize(entry.ImportPath)
		}
		targets = append(targets, StoryTarget{
			ID:         id,
			Title:      title,
			Name:       name,
			ImportPath: importPath,
			URLPath:    "/iframe.html?id=" + urlQueryEscape(id) + "&viewMode=story",
		})
	}
	return targets, nil
}

func FindStoryIndex(staticDir string) []string {
	return []string{
		filepath.Join(staticDir, "index.json"),
		filepath.Join(staticDir, "stories.json"),
	}
}

type SelectOptions struct {
	ChangedFiles []string
	UIGlobs      []string
	Stories      []StoryTarget
	Mapping      config.VisualConfig
	All          bool
	RepoRoot     string
}

func SelectTargets(opt SelectOptions) []StoryTarget {
	if opt.All {
		out := append([]StoryTarget{}, opt.Stories...)
		sortStories(out)
		return out
	}
	uiChanged := filterUI(opt.ChangedFiles, opt.UIGlobs)
	var affected map[string]struct{}
	if len(opt.Stories) > 0 && len(opt.ChangedFiles) > 0 {
		affected = affectedFiles(opt.RepoRoot, opt.ChangedFiles)
	}
	selected := map[string]StoryTarget{}

	for _, story := range opt.Stories {
		if storyAffected(story, uiChanged, affected) {
			selected[story.ID] = story
		}
	}
	for _, filePath := range opt.ChangedFiles {
		for _, rule := range opt.Mapping.Stories {
			if !globx.MatchAny(filePath, rule.Files) {
				continue
			}
			for _, idPattern := range rule.IDs {
				matched := false
				for _, story := range opt.Stories {
					if globx.Match(story.ID, idPattern) || story.ID == idPattern {
						selected[story.ID] = story
						matched = true
					}
				}
				if !matched && !strings.Contains(idPattern, "*") {
					selected[idPattern] = StoryTarget{
						ID:      idPattern,
						Title:   idPattern,
						Name:    idPattern,
						URLPath: "/iframe.html?id=" + urlQueryEscape(idPattern) + "&viewMode=story",
					}
				}
			}
			for _, urlPath := range rule.Paths {
				id := "url:" + urlPath
				selected[id] = StoryTarget{ID: id, Title: urlPath, Name: urlPath, URLPath: urlPath}
			}
		}
	}

	if len(selected) == 0 {
		for _, filePath := range uiChanged {
			if strings.HasSuffix(filePath, ".css") || strings.HasSuffix(filePath, ".scss") || strings.HasSuffix(filePath, ".less") {
				for _, story := range opt.Stories {
					selected[story.ID] = story
				}
				break
			}
		}
	}

	out := make([]StoryTarget, 0, len(selected))
	for _, story := range selected {
		out = append(out, story)
	}
	sortStories(out)
	return out
}

func filterUI(files, globs []string) []string {
	if len(globs) == 0 {
		globs = []string{"**/*.tsx", "**/*.jsx", "**/*.vue", "**/*.svelte", "**/*.css", "**/*.scss", "**/*.less"}
	}
	var out []string
	for _, f := range files {
		if globx.MatchAny(f, globs) {
			out = append(out, f)
		}
	}
	return out
}

func storyAffected(story StoryTarget, uiChanged []string, affected map[string]struct{}) bool {
	if story.ImportPath != "" {
		importPath := strings.TrimPrefix(story.ImportPath, "./")
		if _, ok := affected[importPath]; ok {
			return true
		}
	}
	for _, filePath := range uiChanged {
		if storyMatchesFile(story, filePath) {
			return true
		}
	}
	return false
}

func storyMatchesFile(story StoryTarget, filePath string) bool {
	normalized := globx.Normalize(filePath)
	if story.ImportPath != "" {
		importPath := strings.TrimPrefix(story.ImportPath, "./")
		if importPath == normalized || strings.HasSuffix(importPath, "/"+normalized) || strings.HasSuffix(normalized, importPath) {
			return true
		}
		storyDir := path.Dir(importPath)
		fileDir := path.Dir(normalized)
		if storyDir == fileDir && componentStem(importPath) == componentStem(normalized) {
			return true
		}
		if storyDir == fileDir && isStyle(normalized) {
			return true
		}
	}
	stem := componentStem(normalized)
	if stem == "" || isGenericStem(stem) {
		return false
	}
	return strings.Contains(strings.ToLower(story.ID), stem) || strings.Contains(strings.ToLower(story.Title), stem)
}

func componentStem(filePath string) string {
	base := path.Base(filePath)
	base = strings.TrimSuffix(base, path.Ext(base))
	base = strings.TrimSuffix(base, ".stories")
	base = strings.TrimSuffix(base, ".story")
	base = strings.TrimSuffix(base, ".module")
	return strings.ToLower(base)
}

func isGenericStem(stem string) bool {
	if len(stem) < 3 {
		return true
	}
	switch stem {
	case "index", "styles", "style", "types", "type", "utils", "util",
		"helpers", "helper", "constants", "const", "config", "common",
		"shared", "main", "app", "page", "layout", "theme", "tokens",
		"reset", "global", "globals", "base", "default":
		return true
	default:
		return false
	}
}

func isStyle(filePath string) bool {
	return strings.HasSuffix(filePath, ".css") || strings.HasSuffix(filePath, ".scss") || strings.HasSuffix(filePath, ".less")
}

func affectedFiles(root string, changed []string) map[string]struct{} {
	affected := map[string]struct{}{}
	if len(changed) == 0 {
		return affected
	}
	for _, f := range changed {
		affected[globx.Normalize(f)] = struct{}{}
	}
	if root == "" {
		return affected
	}
	graph := buildImportGraph(root)
	// Reverse walk: if A imports B and B changed, A is affected.
	changedQueue := append([]string{}, changed...)
	seen := map[string]struct{}{}
	for _, f := range changedQueue {
		seen[globx.Normalize(f)] = struct{}{}
	}
	for len(changedQueue) > 0 {
		cur := globx.Normalize(changedQueue[0])
		changedQueue = changedQueue[1:]
		for _, importer := range graph.reverse[cur] {
			if _, ok := seen[importer]; ok {
				continue
			}
			seen[importer] = struct{}{}
			affected[importer] = struct{}{}
			changedQueue = append(changedQueue, importer)
		}
		// Also mark resolved relative imports of the changed file as related.
		for _, dep := range graph.forward[cur] {
			affected[dep] = struct{}{}
		}
	}
	return affected
}

type importGraph struct {
	forward map[string][]string
	reverse map[string][]string
}

func buildImportGraph(root string) importGraph {
	g := importGraph{forward: map[string][]string{}, reverse: map[string][]string{}}
	type codeFile struct {
		abs string
		rel string
	}
	walked := map[string]struct{}{}
	var codeFiles []codeFile
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if d != nil && d.IsDir() {
				base := d.Name()
				if base == ".git" || base == "node_modules" || base == "vendor" || base == "dist" || base == ".visual-diff" {
					return filepath.SkipDir
				}
			}
			return nil
		}
		if d.IsDir() {
			base := d.Name()
			if base == ".git" || base == "node_modules" || base == "vendor" || base == "dist" || base == ".visual-diff" {
				return filepath.SkipDir
			}
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return nil
		}
		rel = globx.Normalize(rel)
		walked[rel] = struct{}{}
		if !d.IsDir() && imports.IsCodeFile(rel) {
			codeFiles = append(codeFiles, codeFile{abs: p, rel: rel})
		}
		return nil
	})
	resolver := imports.NewResolver(root)
	for _, f := range codeFiles {
		raw, err := os.ReadFile(f.abs)
		if err != nil {
			continue
		}
		for _, ref := range imports.Extract(f.rel, string(raw)) {
			targets, isLocal := resolver.Resolve(f.rel, ref.Specifier)
			candidates := resolveTargetCandidates(walked, targets, isLocal)
			for _, cand := range candidates {
				g.forward[f.rel] = append(g.forward[f.rel], cand)
				g.reverse[cand] = append(g.reverse[cand], f.rel)
			}
		}
	}
	return g
}

func resolveTargetCandidates(walked map[string]struct{}, targets []string, isLocal bool) []string {
	var matched []string
	seen := map[string]struct{}{}
	for _, resolved := range targets {
		for _, cand := range resolveCandidates(walked, resolved, isLocal) {
			if _, ok := seen[cand]; ok {
				continue
			}
			seen[cand] = struct{}{}
			matched = append(matched, cand)
		}
	}
	if len(matched) > 0 {
		return matched
	}
	if len(targets) > 0 && targets[0] != "" && !strings.Contains(targets[0], "://") {
		return []string{globx.Normalize(targets[0])}
	}
	return nil
}

func resolveCandidates(walked map[string]struct{}, resolved string, isLocal bool) []string {
	if resolved == "" || strings.Contains(resolved, "://") {
		return nil
	}
	if !isLocal && !pathExists(walked, resolved) {
		// bare specifier: still record the raw path for suffix matching
		return []string{resolved}
	}
	exts := []string{"", ".ts", ".tsx", ".js", ".jsx", ".mjs", ".cjs", ".go", ".vue", ".svelte", ".css", ".scss", ".less"}
	var out []string
	for _, ext := range exts {
		cand := globx.Normalize(resolved + ext)
		if _, ok := walked[cand]; ok {
			out = append(out, cand)
		}
	}
	for _, ext := range []string{".ts", ".tsx", ".js", ".jsx", ".mjs", ".cjs"} {
		cand := globx.Normalize(path.Join(resolved, "index"+ext))
		if _, ok := walked[cand]; ok {
			out = append(out, cand)
		}
	}
	return out
}

func pathExists(walked map[string]struct{}, p string) bool {
	_, ok := walked[globx.Normalize(p)]
	return ok
}

func sortStories(stories []StoryTarget) {
	for i := 0; i < len(stories); i++ {
		for j := i + 1; j < len(stories); j++ {
			if stories[j].ID < stories[i].ID {
				stories[i], stories[j] = stories[j], stories[i]
			}
		}
	}
}

func urlQueryEscape(s string) string {
	replacer := strings.NewReplacer(
		" ", "%20",
		"&", "%26",
		"?", "%3F",
		"#", "%23",
	)
	return replacer.Replace(s)
}
