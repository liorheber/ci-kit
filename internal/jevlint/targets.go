package jevlint

import (
	"strings"

	"github.com/liorheber/ci-kit/internal/config"
	"github.com/liorheber/ci-kit/internal/diffparse"
	"github.com/liorheber/ci-kit/internal/gitx"
	"github.com/liorheber/ci-kit/internal/globx"
)

func inScope(file string, paths, types, exclude []string) bool {
	if globx.MatchAny(file, exclude) || len(paths) > 0 && !globx.MatchAny(file, paths) {
		return false
	}
	for _, ext := range types {
		if strings.HasSuffix(file, "."+strings.TrimPrefix(ext, ".")) {
			return true
		}
	}
	return len(types) == 0
}

// A bare name such as node_modules matches a path component at any depth.
// Slash-containing paths start at the repository root. Both include descendants.
func ignorePatterns(ignore []string) []string {
	var patterns []string
	for _, raw := range ignore {
		p := strings.TrimSuffix(strings.ReplaceAll(raw, "\\", "/"), "/")
		if !strings.Contains(p, "/") {
			p = "**/" + p
		}
		patterns = append(patterns, p)
		if !strings.HasSuffix(p, "/**") {
			patterns = append(patterns, p+"/**")
		}
	}
	return patterns
}

func selectFiles(cfg config.File, files []gitx.ChangedFile) []gitx.ChangedFile {
	if len(cfg.Ignore)+len(cfg.FileTypes) == 0 {
		return files
	}
	ignore := ignorePatterns(cfg.Ignore)
	var selected []gitx.ChangedFile
	for _, f := range files {
		if inScope(f.Path, nil, cfg.FileTypes, ignore) && (f.OldPath == "" || !globx.MatchAny(f.OldPath, ignore)) {
			selected = append(selected, f)
		}
	}
	return selected
}

// A request's file list and its hunks must come from exactly the same selection.
func selectedDiffs(files []gitx.ChangedFile, diffs []diffparse.FileDiff) []diffparse.FileDiff {
	paths := make(map[string]bool, len(files))
	for _, f := range files {
		paths[f.Path] = true
	}
	var selected []diffparse.FileDiff
	for _, d := range diffs {
		if paths[d.Path] {
			selected = append(selected, d)
		}
	}
	return selected
}

type decisionMatch struct {
	files    int
	selected int
	partial  bool
}

type decisionBatch struct {
	files []gitx.ChangedFile
	rules []config.JevRule
}

// when_changed activates a question. Only paths, file_types and exclude
// narrow the evidence. Batch questions with identical evidence together.
func selectDecisions(rules []config.JevRule, changed []gitx.ChangedFile) ([]decisionBatch, map[string]*decisionMatch) {
	var batches []decisionBatch
	matches := make(map[string]*decisionMatch)
	byFiles := make(map[string]int)
	for _, r := range rules {
		var files []gitx.ChangedFile
		var key strings.Builder
		triggers := 0
		for _, f := range changed {
			if !inScope(f.Path, r.Paths, r.FileTypes, r.Exclude) || f.OldPath != "" && globx.MatchAny(f.OldPath, r.Exclude) {
				continue
			}
			files = append(files, f)
			key.WriteString(f.Path)
			key.WriteByte(0) // Git paths cannot contain NUL.
			if len(r.WhenChanged) == 0 || globx.MatchAny(f.Path, r.WhenChanged) || (f.OldPath != "" && globx.MatchAny(f.OldPath, r.WhenChanged)) {
				triggers++
			}
		}
		if triggers == 0 {
			continue
		}
		matches[r.ID] = &decisionMatch{files: triggers, selected: len(files)}
		idx, ok := byFiles[key.String()]
		if !ok {
			idx = len(batches)
			byFiles[key.String()] = idx
			batches = append(batches, decisionBatch{files: files})
		}
		batches[idx].rules = append(batches[idx].rules, r)
	}
	return batches, matches
}
