package prbrief

import (
	"path"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/liorheber/ci-kit/internal/changefacts"
	"github.com/liorheber/ci-kit/internal/githubx"
	"github.com/liorheber/ci-kit/internal/gitx"
)

type Commit = gitx.Commit

type Input struct {
	Title   string
	Body    string
	Labels  []string
	Author  string
	BaseRef string
	HeadRef string
	Commits []Commit
	Files   []gitx.ChangedFile
	Root    string
}

type FileGroup struct {
	Name  string             `json:"name"`
	Files []gitx.ChangedFile `json:"files"`
}

type BlastRadius struct {
	FileCount     int            `json:"file_count"`
	Added         int            `json:"added"`
	Modified      int            `json:"modified"`
	Deleted       int            `json:"deleted"`
	Renamed       int            `json:"renamed"`
	Groups        int            `json:"groups"`
	Tags          map[string]int `json:"tags"`
	ImporterCount int            `json:"importer_count"`
	Importers     []string       `json:"importers"`
}

type Brief struct {
	Changes        []changefacts.Fact `json:"changes"`
	Dependencies   []changefacts.Fact `json:"dependencies"`
	ChangesLimited bool               `json:"changes_limited,omitempty"`
	ReviewPlan     []ReviewItem       `json:"review_plan"`
	TestGaps       int                `json:"test_gaps"`
	ScanLimited    bool               `json:"scan_limited"`
	Title          string             `json:"title"`
	Classification string             `json:"classification"`
	Intent         string             `json:"intent"`
	Issues         []int              `json:"issues"`
	Author         string             `json:"author"`
	BaseRef        string             `json:"base_ref"`
	HeadRef        string             `json:"head_ref"`
	Labels         []string           `json:"labels"`
	Commits        []Commit           `json:"commits"`
	BlastRadius    BlastRadius        `json:"blast_radius"`
	Groups         []FileGroup        `json:"groups"`
	Risks          []string           `json:"risks"`
	Checklist      []string           `json:"checklist"`
	Markdown       string             `json:"markdown"`
}

var (
	issueRE          = regexp.MustCompile(`(?i)(?:^|[\s(\[,])(?:(?:close[sd]?|fix(?:e[sd])?|resolve[sd]?|refs?)\s+)?#([1-9]\d*)\b`)
	cssColorPrefixRE = regexp.MustCompile(`(?i)(?:(?:background|border|text|font|accent|caret|outline|column-rule)?-?color|background|border|fill|stroke|hex)\s*[:=]\s*$`)
	conventional     = regexp.MustCompile(`(?i)^(feat|fix|bug|refactor|docs|chore|ci|perf|test|build|revert)(\(.+\))?!?:`)
	migratWordRE     = regexp.MustCompile(`\bmigrat(?:e[ds]?|ing|ions?)\b`)
	bugfixWordRE     = regexp.MustCompile(`\b(?:fix(?:e[ds]|ing)?|bug(?:fix(?:es)?|s)?|hotfix(?:es)?)\b`)
	refactorWordRE   = regexp.MustCompile(`\brefactor(?:e[ds]|ing|s)?\b`)
	docsWordRE       = regexp.MustCompile(`\b(?:docs?|documentation|readme)\b`)
	testDirRE        = regexp.MustCompile(`(^|/)(test|tests|__tests__)(/|$)`)
	testFileRE       = regexp.MustCompile(`\.(test|spec)\.`)
	schemaExtRE      = regexp.MustCompile(`(?i)\.(sql|prisma)$`)
	migrationRE      = regexp.MustCompile(`(?i)(^|/)migrations?/`)
	uiExtRE          = regexp.MustCompile(`\.(tsx|jsx|vue|svelte|css|scss)$`)
	codeExtRE        = regexp.MustCompile(`\.(go|ts|js|mjs|cjs)$`)
	securityPathRE   = regexp.MustCompile(`(?i)(auth|security|crypto|permission|oauth|jwt)`)
	configPathRE     = regexp.MustCompile(`(?i)(\.env|config\.|settings\.)`)
	htmlCommentRE    = regexp.MustCompile(`<!--[\s\S]*?-->`)
	trailingSpaceRE  = regexp.MustCompile(`[ \t]+\n`)
	multiBlankLineRE = regexp.MustCompile(`\n{3,}`)
)

func Analyze(in Input) Brief {
	return analyze(in, nil)
}

func analyze(in Input, snapshot *impactIndex) Brief {
	text := in.Title + "\n" + in.Body
	for _, c := range in.Commits {
		text += "\n" + c.Subject + "\n" + c.Body
	}
	issues := extractIssues(text)
	groups := groupFiles(in.Files)
	radius := blastRadius(in.Root, in.Files, groups, snapshot)
	intent := describeIntent(in.Body)
	if intent == "" {
		intent = in.Title
	}
	if intent == "" {
		intent = "No pull request description was provided."
	}
	class := classifyChange(in, radius.Tags)
	brief := Brief{
		Changes:        []changefacts.Fact{},
		Dependencies:   []changefacts.Fact{},
		ReviewPlan:     []ReviewItem{},
		Title:          in.Title,
		Classification: class,
		Intent:         intent,
		Issues:         issues,
		Author:         in.Author,
		BaseRef:        in.BaseRef,
		HeadRef:        in.HeadRef,
		Labels:         in.Labels,
		Commits:        in.Commits,
		BlastRadius:    radius,
		Groups:         groups,
		Risks:          riskAreas(in.Files, radius),
		Checklist:      reviewChecklist(class, radius),
	}
	if brief.Issues == nil {
		brief.Issues = []int{}
	}
	if brief.Labels == nil {
		brief.Labels = []string{}
	}
	if brief.Commits == nil {
		brief.Commits = []Commit{}
	}
	if snapshot == nil {
		brief.Markdown = Render(brief)
	}
	return brief
}

func extractIssues(text string) []int {
	cleaned := stripNonProse(text)
	found := map[int]struct{}{}
	for _, m := range issueRE.FindAllStringSubmatchIndex(cleaned, -1) {
		if len(m) < 4 {
			continue
		}
		hashPos := m[2] - 1
		if hashPos > 0 && cssColorPrefixRE.MatchString(cleaned[:hashPos]) {
			continue
		}
		n := atoi(cleaned[m[2]:m[3]])
		if n > 0 {
			found[n] = struct{}{}
		}
	}
	out := make([]int, 0, len(found))
	for n := range found {
		out = append(out, n)
	}
	sort.Ints(out)
	return out
}

func stripNonProse(text string) string {
	cleaned := htmlCommentRE.ReplaceAllString(text, " ")
	cleaned = stripFencedCodeBlocks(cleaned)
	cleaned = stripInlineCode(cleaned)
	return cleaned
}

func stripFencedCodeBlocks(text string) string {
	lines := strings.Split(text, "\n")
	out := make([]string, 0, len(lines))
	inFence := false
	var fenceChar byte
	fenceLen := 0
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if !inFence {
			if len(trimmed) >= 3 && (trimmed[0] == '`' || trimmed[0] == '~') {
				ch := trimmed[0]
				n := 0
				for n < len(trimmed) && trimmed[n] == ch {
					n++
				}
				rest := trimmed[n:]
				if n >= 3 && (ch == '~' || !strings.ContainsRune(rest, '`')) {
					inFence = true
					fenceChar = ch
					fenceLen = n
					continue
				}
			}
			out = append(out, line)
			continue
		}
		if len(trimmed) >= fenceLen && trimmed[0] == fenceChar {
			n := 0
			for n < len(trimmed) && trimmed[n] == fenceChar {
				n++
			}
			if n >= fenceLen && strings.TrimSpace(trimmed[n:]) == "" {
				inFence = false
			}
		}
	}
	return strings.Join(out, "\n")
}

func stripInlineCode(text string) string {
	var b strings.Builder
	b.Grow(len(text))
	i := 0
	for i < len(text) {
		if text[i] != '`' {
			b.WriteByte(text[i])
			i++
			continue
		}
		tickLen := 0
		for i+tickLen < len(text) && text[i+tickLen] == '`' {
			tickLen++
		}
		search := i + tickLen
		closed := -1
		for search < len(text) {
			if text[search] != '`' {
				search++
				continue
			}
			runLen := 0
			for search+runLen < len(text) && text[search+runLen] == '`' {
				runLen++
			}
			if runLen == tickLen {
				closed = search + runLen
				break
			}
			search += runLen
		}
		if closed >= 0 {
			b.WriteByte(' ')
			i = closed
			continue
		}
		b.WriteString(text[i : i+tickLen])
		i += tickLen
	}
	return b.String()
}

func groupFiles(files []gitx.ChangedFile) []FileGroup {
	groups := map[string][]gitx.ChangedFile{}
	for _, file := range files {
		parts := strings.Split(file.Path, "/")
		name := "(root)"
		if len(parts) > 1 {
			if parts[0] == "src" && len(parts) > 2 {
				name = "src/" + parts[1]
			} else {
				name = parts[0]
			}
		}
		groups[name] = append(groups[name], file)
	}
	names := make([]string, 0, len(groups))
	for name := range groups {
		names = append(names, name)
	}
	sort.Strings(names)
	out := make([]FileGroup, 0, len(names))
	for _, name := range names {
		list := groups[name]
		sort.Slice(list, func(i, j int) bool { return list[i].Path < list[j].Path })
		out = append(out, FileGroup{Name: name, Files: list})
	}
	return out
}

func isTest(filePath string) bool {
	return testDirRE.MatchString(filePath) || testFileRE.MatchString(filePath) || strings.HasSuffix(filePath, "_test.go")
}

func classifyPath(filePath string) []string {
	var tags []string
	base := path.Base(filePath)
	if isTest(filePath) {
		tags = append(tags, "tests")
	}
	if strings.HasSuffix(strings.ToLower(filePath), ".md") || strings.HasSuffix(strings.ToLower(filePath), ".mdx") || strings.HasPrefix(filePath, "docs/") {
		tags = append(tags, "docs")
	}
	if strings.HasPrefix(filePath, ".github/") {
		tags = append(tags, "ci")
	}
	if base == "package.json" || base == "go.mod" || base == "go.sum" || strings.HasSuffix(base, ".lock") || base == "package-lock.json" {
		tags = append(tags, "dependencies")
	}
	if schemaExtRE.MatchString(filePath) {
		tags = append(tags, "schema")
	}
	if uiExtRE.MatchString(filePath) {
		tags = append(tags, "ui")
	}
	if codeExtRE.MatchString(filePath) && !contains(tags, "tests") {
		tags = append(tags, "code")
	}
	if migrationRE.MatchString(filePath) {
		tags = append(tags, "migration")
	}
	if securityPathRE.MatchString(filePath) {
		tags = append(tags, "security")
	}
	if configPathRE.MatchString(filePath) || strings.Contains(filePath, "/config/") {
		tags = append(tags, "config")
	}
	if isPublicAPI(filePath) {
		tags = append(tags, "public_api")
	}
	if len(tags) == 0 {
		tags = append(tags, "other")
	}
	return tags
}

func isPublicAPI(filePath string) bool {
	base := path.Base(filePath)
	if strings.HasPrefix(filePath, "pkg/") || strings.HasPrefix(filePath, "api/") {
		return true
	}
	if base == "index.ts" || base == "index.js" || strings.HasSuffix(base, ".d.ts") {
		return true
	}
	return false
}

func blastRadius(root string, files []gitx.ChangedFile, groups []FileGroup, snapshot *impactIndex) BlastRadius {
	tags := map[string]int{}
	added, modified, deleted, renamed := 0, 0, 0, 0
	changed := map[string]struct{}{}
	for _, file := range files {
		changed[file.Path] = struct{}{}
		switch file.Status {
		case gitx.StatusAdded:
			added++
		case gitx.StatusDeleted:
			deleted++
		case gitx.StatusRenamed:
			renamed++
		default:
			modified++
		}
		for _, tag := range classifyPath(file.Path) {
			tags[tag]++
		}
	}
	var importers []string
	if snapshot != nil {
		importers = snapshot.importers
	} else {
		importers = findImporters(root, changed)
	}
	return BlastRadius{
		FileCount:     len(files),
		Added:         added,
		Modified:      modified,
		Deleted:       deleted,
		Renamed:       renamed,
		Groups:        len(groups),
		Tags:          tags,
		ImporterCount: len(importers),
		Importers:     importers,
	}
}

func classifyChange(in Input, tags map[string]int) string {
	blob := strings.ToLower(in.Title + " " + strings.Join(in.Labels, " "))
	for _, c := range in.Commits {
		blob += " " + strings.ToLower(c.Subject)
	}
	switch {
	case conventional.MatchString(in.Title):
		kind := strings.ToLower(conventional.FindStringSubmatch(in.Title)[1])
		switch kind {
		case "feat":
			return "feature"
		case "fix", "bug", "revert":
			return "bugfix"
		case "refactor", "perf", "test":
			return "refactor"
		case "docs":
			return "docs"
		case "ci", "chore", "build":
			return "infra"
		}
	}
	if migratWordRE.MatchString(blob) {
		return "migration"
	}
	if bugfixWordRE.MatchString(blob) {
		return "bugfix"
	}
	if refactorWordRE.MatchString(blob) {
		return "refactor"
	}
	if docsWordRE.MatchString(blob) && tags["code"] == 0 && tags["ui"] == 0 {
		return "docs"
	}
	if tags["migration"] > 0 || tags["schema"] > 0 {
		return "migration"
	}
	if tags["ci"] > 0 && tags["code"] == 0 && tags["ui"] == 0 {
		return "infra"
	}
	if tags["docs"] > 0 && tags["code"] == 0 && tags["ui"] == 0 {
		return "docs"
	}
	if tags["tests"] > 0 && tags["code"] == 0 && tags["ui"] == 0 {
		return "refactor"
	}
	return "feature"
}

func riskAreas(files []gitx.ChangedFile, radius BlastRadius) []string {
	var risks []string
	if radius.Tags["schema"] > 0 || radius.Tags["migration"] > 0 {
		risks = append(risks, "Schema or migration files changed. Confirm rollout order and backward compatibility.")
	}
	if radius.Tags["security"] > 0 {
		risks = append(risks, "Auth or security-related paths changed. Review access control and secret handling.")
	}
	if radius.Tags["config"] > 0 {
		risks = append(risks, "Config or environment files changed. Confirm defaults and secret handling.")
	}
	if radius.Tags["public_api"] > 0 {
		risks = append(risks, "Public API exports changed. Check callers and compatibility.")
	}
	if radius.Tags["dependencies"] > 0 {
		risks = append(risks, "Dependency manifests or lockfiles changed. Check install reproducibility and licenses.")
	}
	if radius.Tags["ci"] > 0 {
		risks = append(risks, "CI workflow files changed. Confirm permissions, secrets, and required checks.")
	}
	if len(files) >= 25 {
		risks = append(risks, "Large change set. Review module by module rather than as one blob.")
	}
	if radius.ImporterCount >= 8 {
		risks = append(risks, "High blast radius: many internal callers reference the changed files.")
	}
	if radius.Tags["ui"] > 0 && radius.Tags["tests"] == 0 {
		risks = append(risks, "UI files changed without test files in the same pull request.")
	}
	if len(risks) == 0 {
		risks = append(risks, "No high-signal risk markers detected from paths alone. Still review behavior at the call sites.")
	}
	return risks
}

func reviewChecklist(class string, radius BlastRadius) []string {
	items := []string{
		"Does the title and description match the actual diff?",
		"Are linked issues the right ones, and do they describe the user-facing problem?",
	}
	if radius.Tags["ui"] > 0 {
		items = append(items, "Do visual or interaction changes match the intended states, including empty and error?")
	}
	if radius.Tags["schema"] > 0 {
		items = append(items, "Are schema changes documented and safe to apply on existing data?")
	}
	if radius.Tags["security"] > 0 {
		items = append(items, "Are authz checks still enforced on every changed path?")
	}
	if radius.Tags["public_api"] > 0 {
		items = append(items, "Do public API changes stay backward compatible, or is the break documented?")
	}
	if radius.Tags["dependencies"] > 0 {
		items = append(items, "Are new packages necessary, maintained, and license-compatible?")
	}
	if radius.Tags["ci"] > 0 {
		items = append(items, "Do workflow changes keep least-privilege permissions?")
	}
	if radius.Tags["tests"] == 0 {
		items = append(items, "If behavior changed, where is the regression coverage?")
	} else {
		items = append(items, "Do the touched tests fail without the production change?")
	}
	if radius.Tags["docs"] > 0 {
		items = append(items, "Do docs describe the new behavior rather than the old one?")
	}
	if radius.ImporterCount > 0 {
		items = append(items, "Have the internal callers of the changed files been considered?")
	}
	_ = class
	return items
}

func describeIntent(body string) string {
	cleaned := htmlCommentRE.ReplaceAllString(body, "")
	cleaned = strings.TrimSpace(cleaned)
	if cleaned == "" {
		return ""
	}
	cleaned = trailingSpaceRE.ReplaceAllString(cleaned, "\n")
	cleaned = multiBlankLineRE.ReplaceAllString(cleaned, "\n\n")
	if utf8.RuneCountInString(cleaned) > 1200 {
		runes := []rune(cleaned)
		return string(runes[:1197]) + "..."
	}
	return cleaned
}

func details(b Brief) string {
	var out strings.Builder

	out.WriteString("## Why this happened\n\n")
	out.WriteString(githubx.EscapeMarkdownText(b.Intent))
	out.WriteString("\n\n")
	author := b.Author
	if author == "" {
		author = "unknown"
	}
	base := b.BaseRef
	if base == "" {
		base = "base"
	}
	head := b.HeadRef
	if head == "" {
		head = "HEAD"
	}
	out.WriteString("- Classification: " + b.Classification + "\n")
	out.WriteString("- Author: " + githubx.EscapeMarkdownInline(author) + "\n")
	out.WriteString("- Branch: " + githubx.EscapeInlineCode(head) + " into " + githubx.EscapeInlineCode(base) + "\n")
	if len(b.Labels) > 0 {
		out.WriteString("- Labels: ")
		for i, l := range b.Labels {
			if i > 0 {
				out.WriteString(", ")
			}
			out.WriteString(githubx.EscapeInlineCode(l))
		}
		out.WriteString("\n")
	}
	if len(b.Issues) > 0 {
		out.WriteString("- Linked issues: ")
		for i, n := range b.Issues {
			if i > 0 {
				out.WriteString(", ")
			}
			out.WriteString("#" + itoa(n))
		}
		out.WriteString("\n")
	} else {
		out.WriteString("- Linked issues: none detected in the title, body, or commits\n")
	}
	if len(b.Commits) > 0 {
		out.WriteString("- Commits (" + itoa(len(b.Commits)) + "): ")
		limit := len(b.Commits)
		if limit > 8 {
			limit = 8
		}
		for i := 0; i < limit; i++ {
			if i > 0 {
				out.WriteString("; ")
			}
			out.WriteString(githubx.EscapeMarkdownInline(b.Commits[i].Subject))
		}
		if len(b.Commits) > 8 {
			out.WriteString("; ...")
		}
		out.WriteString("\n")
	}
	r := b.BlastRadius
	out.WriteString("- Blast radius: " + itoa(r.FileCount) + " file(s) across " + itoa(r.Groups) + " group(s) (" +
		itoa(r.Added) + " added, " + itoa(r.Modified) + " modified, " + itoa(r.Deleted) + " deleted, " + itoa(r.Renamed) + " renamed)")
	if r.ImporterCount > 0 {
		out.WriteString("; " + itoa(r.ImporterCount) + " internal importer(s)")
	}
	out.WriteString("\n")

	out.WriteString("\n## How it's happening\n\n")
	if len(b.Groups) == 0 {
		out.WriteString("No changed files were detected against the base branch.\n")
	} else {
		for _, g := range b.Groups {
			out.WriteString("### " + githubx.EscapeMarkdownInline(g.Name) + "\n\n")
			for _, f := range g.Files {
				out.WriteString("- " + githubx.EscapeInlineCode(string(f.Status)) + " " + githubx.EscapeInlineCode(f.Path))
				if f.OldPath != "" {
					out.WriteString(" (from " + githubx.EscapeInlineCode(f.OldPath) + ")")
				}
				out.WriteString("\n")
			}
			out.WriteString("\n")
		}
	}
	if r.ImporterCount > 0 {
		out.WriteString("### Internal callers\n\n")
		limit := len(r.Importers)
		if limit > 20 {
			limit = 20
		}
		for i := 0; i < limit; i++ {
			out.WriteString("- " + githubx.EscapeInlineCode(r.Importers[i]) + "\n")
		}
		if len(r.Importers) > 20 {
			out.WriteString("- ...\n")
		}
		out.WriteString("\n")
	}
	return out.String()
}

func contains(items []string, want string) bool {
	for _, item := range items {
		if item == want {
			return true
		}
	}
	return false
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

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}
