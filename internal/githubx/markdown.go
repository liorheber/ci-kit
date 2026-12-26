package githubx

import (
	"strings"
)

// EscapeInlineCode wraps s in a CommonMark inline code span that cannot be
// broken out of by backticks or newlines in s.
func EscapeInlineCode(s string) string {
	s = collapseNewlines(s)
	maxRun := 0
	cur := 0
	for i := 0; i < len(s); i++ {
		if s[i] == '`' {
			cur++
			if cur > maxRun {
				maxRun = cur
			}
		} else {
			cur = 0
		}
	}
	fence := strings.Repeat("`", maxRun+1)
	if s != "" {
		needsPad := maxRun > 0 || strings.HasPrefix(s, "`") || strings.HasSuffix(s, "`")
		if !needsPad && len(s) >= 2 && s[0] == ' ' && s[len(s)-1] == ' ' && strings.Trim(s, " ") != "" {
			needsPad = true
		}
		if needsPad {
			return fence + " " + s + " " + fence
		}
	}
	return fence + s + fence
}

// EscapeInlineCodeTableCell formats s as an inline code span that is also safe
// inside a GFM table cell (escaping pipes and collapsing newlines).
func EscapeInlineCodeTableCell(s string) string {
	s = collapseNewlines(s)
	s = strings.ReplaceAll(s, "|", `\|`)
	return EscapeInlineCode(s)
}

// EscapeTableCell escapes untrusted text for safe interpolation into a GFM
// table cell.
func EscapeTableCell(s string) string {
	s = collapseNewlines(s)
	s = escapeInlineMarkdown(s)
	s = strings.ReplaceAll(s, "|", `\|`)
	s = neutralizeMentions(s)
	return s
}

// EscapeMarkdownText escapes untrusted multi-line prose for safe interpolation
// into a GitHub Markdown comment, neutralizing HTML tags, Markdown links and
// formatting, headings, list/rule prefixes, slash commands, and @mentions.
func EscapeMarkdownText(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	lines := strings.Split(s, "\n")
	for i, line := range lines {
		line = escapeInlineMarkdown(line)
		line = neutralizeMentions(line)
		line = neutralizeLinePrefix(line)
		lines[i] = line
	}
	return strings.Join(lines, "\n")
}

// EscapeMarkdownInline escapes untrusted single-line prose (such as commit
// subjects, authors, and group names) by collapsing newlines to spaces and
// applying EscapeMarkdownText.
func EscapeMarkdownInline(s string) string {
	return EscapeMarkdownText(collapseNewlines(s))
}

func collapseNewlines(s string) string {
	s = strings.ReplaceAll(s, "\r\n", " ")
	s = strings.ReplaceAll(s, "\r", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	return s
}

func escapeInlineMarkdown(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '\\':
			b.WriteString(`\\`)
		case '<':
			b.WriteString("&lt;")
		case '>':
			b.WriteString("&gt;")
		case '[', ']', '`', '*', '_', '~':
			b.WriteByte('\\')
			b.WriteByte(s[i])
		default:
			b.WriteByte(s[i])
		}
	}
	return b.String()
}

func neutralizeMentions(s string) string {
	if !strings.ContainsRune(s, '@') {
		return s
	}
	var b strings.Builder
	b.Grow(len(s) + 8)
	for i := 0; i < len(s); i++ {
		b.WriteByte(s[i])
		if s[i] == '@' && i+1 < len(s) && isMentionStart(s[i+1]) {
			b.WriteString("\u200b")
		}
	}
	return b.String()
}

func isMentionStart(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_' || c == '-'
}

func neutralizeLinePrefix(line string) string {
	idx := 0
	for idx < len(line) && (line[idx] == ' ' || line[idx] == '\t') {
		idx++
	}
	if idx >= len(line) {
		return line
	}
	switch line[idx] {
	case '#', '-', '+', '=', '/':
		return line[:idx] + `\` + line[idx:]
	}
	if line[idx] >= '0' && line[idx] <= '9' {
		j := idx
		for j < len(line) && line[j] >= '0' && line[j] <= '9' {
			j++
		}
		if j < len(line) && (line[j] == '.' || line[j] == ')') && (j+1 == len(line) || line[j+1] == ' ' || line[j+1] == '\t') {
			return line[:j] + `\` + line[j:]
		}
	}
	return line
}
