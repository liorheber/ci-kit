package release

import (
	"path"
	"regexp"
	"strings"

	"github.com/liorheber/ci-kit/internal/review"
)

// A proposal is a quotation, never an edit to the selected release copy.
// Keep it out of JSON, history, model input and publication.
type docProposal struct {
	text     string
	location Evidence
	overlap  int
}

var (
	plainParagraph = regexp.MustCompile(`^[A-Z][A-Za-z ,'-]+(?:\. [A-Z][A-Za-z ,'-]+)?\.$`)
	topicWords     = regexp.MustCompile(`[a-z]{4,}`)
)

func topics(s string) map[string]bool {
	words := map[string]bool{}
	for _, w := range topicWords.FindAllString(strings.ToLower(s), -1) {
		switch w {
		case "from", "with", "that", "this", "your", "when", "will", "have", "also", "more", "than", "into", "their", "they", "these", "which", "using", "before", "after":
			continue
		}
		words[w] = true
	}
	return words
}

// Rank added prose by shared subject matter. An unrelated how-to, a command
// example or a restatement of the author's draft is not a useful alternative.
func (p *docProposal) consider(subject map[string]bool, e Evidence, text string) {
	if len(subject) < 3 || len(text) > 200 || !plainParagraph.MatchString(text) {
		return
	}
	shared, extra := 0, 0
	for word := range topics(text) {
		if subject[word] {
			shared++
		} else {
			extra++
		}
	}
	if shared < 3 || shared <= p.overlap || extra < 2 || review.Sanitize(text) != text {
		return
	}
	*p = docProposal{text: text, location: e, overlap: shared}
}

// A zero-context diff cannot distinguish a paragraph from part of a
// code sample. Check the best match against the exact committed blob.
func (p docProposal) standalone(cwd string) bool {
	e := p.location
	if e.Line < 1 {
		return false
	}
	src, err := boundedHistory(cwd, "cat-file", "blob", e.SHA+":"+e.Path)
	if err != nil || len(src) > 256<<10 {
		return false
	}
	lines := strings.Split(src, "\n")
	i := e.Line - 1
	if i >= len(lines) || strings.TrimSuffix(lines[i], "\r") != p.text ||
		i > 0 && strings.TrimSpace(lines[i-1]) != "" || i+1 < len(lines) && strings.TrimSpace(lines[i+1]) != "" {
		return false
	}
	fence := ""
	comment := false
	for _, line := range lines[:i] {
		s := strings.TrimSpace(line)
		switch {
		case comment:
			comment = !strings.Contains(s, "-->")
		case fence != "":
			if strings.HasPrefix(s, fence) && strings.Trim(s, fence[:1]) == "" {
				fence = ""
			}
		case strings.HasPrefix(s, "```"), strings.HasPrefix(s, "~~~"):
			fence = s[:len(s)-len(strings.TrimLeft(s, s[:1]))]
		case strings.Contains(s, "<!--"):
			comment = !strings.Contains(s, "-->")
		}
	}
	return fence == "" && !comment
}

func publicDoc(name string) bool {
	s := strings.ToLower(name)
	return path.Base(s) == "readme.md" || strings.HasPrefix(s, "docs/") && strings.HasSuffix(s, ".md")
}
