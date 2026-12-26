package diffparse

import (
	"regexp"
	"strings"

	"github.com/liorheber/ci-kit/internal/gitx"
)

type LineKind string

const (
	KindAdd     LineKind = "add"
	KindDel     LineKind = "del"
	KindContext LineKind = "context"
)

type Line struct {
	Kind    LineKind `json:"kind"`
	Text    string   `json:"text"`
	OldLine int      `json:"old_line,omitempty"`
	NewLine int      `json:"new_line,omitempty"`
}

type Hunk struct {
	OldStart int    `json:"old_start"`
	NewStart int    `json:"new_start"`
	Lines    []Line `json:"lines"`
}

type FileDiff struct {
	Path    string `json:"path"`
	OldPath string `json:"old_path,omitempty"`
	Hunks   []Hunk `json:"hunks"`
}

var hunkHeader = regexp.MustCompile(`^@@ -(\d+)(?:,\d+)? \+(\d+)(?:,\d+)? @@`)

func ParseUnified(diffText string) []FileDiff {
	var files []FileDiff
	var current *FileDiff
	var hunk *Hunk
	oldLine, newLine := 0, 0

	flushHunk := func() {
		if current != nil && hunk != nil {
			current.Hunks = append(current.Hunks, *hunk)
		}
		hunk = nil
	}
	flushFile := func() {
		flushHunk()
		if current != nil && (current.Path != "" || current.OldPath != "") {
			if current.Path == "" {
				current.Path = current.OldPath
			}
			files = append(files, *current)
		}
		current = nil
	}

	for _, raw := range strings.Split(diffText, "\n") {
		if strings.HasPrefix(raw, "diff --git ") {
			flushFile()
			current = &FileDiff{}
			continue
		}
		if current == nil {
			continue
		}
		if strings.HasPrefix(raw, "--- ") {
			value := strings.TrimSpace(raw[4:])
			if value != "/dev/null" {
				current.OldPath = normalizeDiffPath(value)
			}
			continue
		}
		if strings.HasPrefix(raw, "+++ ") {
			value := strings.TrimSpace(raw[4:])
			if value != "/dev/null" {
				current.Path = normalizeDiffPath(value)
			} else if current.OldPath != "" {
				current.Path = current.OldPath
			}
			continue
		}
		if m := hunkHeader.FindStringSubmatch(raw); m != nil {
			flushHunk()
			oldLine = atoi(m[1])
			newLine = atoi(m[2])
			hunk = &Hunk{OldStart: oldLine, NewStart: newLine}
			continue
		}
		if hunk == nil {
			continue
		}
		if strings.HasPrefix(raw, "\\") {
			continue
		}
		switch {
		case strings.HasPrefix(raw, "+"):
			hunk.Lines = append(hunk.Lines, Line{Kind: KindAdd, Text: raw[1:], NewLine: newLine})
			newLine++
		case strings.HasPrefix(raw, "-"):
			hunk.Lines = append(hunk.Lines, Line{Kind: KindDel, Text: raw[1:], OldLine: oldLine})
			oldLine++
		case strings.HasPrefix(raw, " ") || raw == "":
			text := raw
			if strings.HasPrefix(raw, " ") {
				text = raw[1:]
			}
			hunk.Lines = append(hunk.Lines, Line{Kind: KindContext, Text: text, OldLine: oldLine, NewLine: newLine})
			oldLine++
			newLine++
		}
	}
	flushFile()
	return files
}

func Load(cwd, base, head string) ([]FileDiff, error) {
	text, err := gitx.UnifiedDiff(cwd, base, head)
	if err != nil {
		return nil, err
	}
	return ParseUnified(text), nil
}

func AddedLines(file FileDiff) []Line {
	var out []Line
	for _, hunk := range file.Hunks {
		for _, line := range hunk.Lines {
			if line.Kind == KindAdd {
				out = append(out, line)
			}
		}
	}
	return out
}

func normalizeDiffPath(value string) string {
	value = strings.TrimPrefix(value, "a/")
	value = strings.TrimPrefix(value, "b/")
	return strings.ReplaceAll(value, "\\", "/")
}

func atoi(s string) int {
	n := 0
	for _, c := range s {
		if c < '0' || c > '9' {
			return n
		}
		n = n*10 + int(c-'0')
	}
	return n
}
