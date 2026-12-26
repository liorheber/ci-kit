package prbrief

import (
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/liorheber/ci-kit/internal/githubx"
	"github.com/liorheber/ci-kit/internal/gitx"
	"github.com/liorheber/ci-kit/internal/globx"
	"github.com/liorheber/ci-kit/internal/imports"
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
	Title          string      `json:"title"`
	Classification string      `json:"classification"`
	Intent         string      `json:"intent"`
	Issues         []int       `json:"issues"`
	Author         string      `json:"author"`
	BaseRef        string      `json:"base_ref"`
	HeadRef        string      `json:"head_ref"`
	Labels         []string    `json:"labels"`
	Commits        []Commit    `json:"commits"`
	BlastRadius    BlastRadius `json:"blast_radius"`
	Groups         []FileGroup `json:"groups"`
	Risks          []string    `json:"risks"`
	Checklist      []string    `json:"checklist"`
	Markdown       string      `json:"markdown"`
}

var (
	htmlCommentRE    = regexp.MustCompile(`<!--[\s\S]*?-->`)
	trailingSpaceRE  = regexp.MustCompile(`[ \t]+\n`)
	multiNewlineRE   = regexp.MustCompile(`\n{3,}`)
	issueRE          = regexp.MustCompile(`(?i)(?:^|[\s(\[,])(?:(?:close[sd]?|fix(?:e[sd])?|resolve[sd]?|refs?)\s+)?#([1-9]\d*)\b`)
	cssColorPrefixRE = regexp.MustCompile(`(?i)(?:(?:background|border|text|font|accent|caret|outline|column-rule)?-?color|background|border|fill|stroke|hex)\s*[:=]\s*$`)
	conventional     = regexp.MustCompile(`(?i)^(feat|fix|bug|refactor|docs|chore|ci|perf|test|build|revert)(\(.+\))?!?:`)
	migratWordRE     = regexp.MustCompile(`\bmigrat(?:e[ds]?|ing|ions?)\b`)
	bugfixWordRE     = regexp.MustCompile(`\b(?:fix(?:e[ds]|ing)?|bug(?:fix(?:es)?|s)?|hotfix(?:es)?)\b`)
	refactorWordRE   = regexp.MustCompile(`\brefactor(?:e[ds]|ing|s)?\b`)
	docsWordRE       = regexp.MustCompile(`\b(?:docs?|documentation|readme)\b`)
)

func Analyze(in Input) Brief {
	text := in.Title + "\n" + in.Body
	for _, c := range in.Commits {
		text += "\n" + c.Subject + "\n" + c.Body
	}
	issues := extractIssues(text)
	groups := groupFiles(in.Files)
	radius := blastRadius(in.Root, in.Files, groups)
	intent := describeIntent(in.Body)
	if intent == "" {
		intent = in.Title
	}
	if intent == "" {
		intent = "No pull request description was provided."
	}
	class := classifyChange(in)
	brief := Brief{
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
		Checklist:      reviewChecklist(in.Files, class, radius),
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
	brief.Markdown = Render(brief)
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

func classifyPath(filePath string) []string {
	var tags []string
	base := path.Base(filePath)
	if regexp.MustCompile(`(^|/)(test|tests|__tests__)(/|$)`).MatchString(filePath) || regexp.MustCompile(`\.(test|spec)\.`).MatchString(filePath) || strings.HasSuffix(filePath, "_test.go") {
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
	if regexp.MustCompile(`\.(sql|prisma)$`).MatchString(filePath) || strings.Contains(strings.ToLower(base), "schema") {
		tags = append(tags, "schema")
	}
	if regexp.MustCompile(`\.(tsx|jsx|vue|svelte|css|scss)$`).MatchString(filePath) {
		tags = append(tags, "ui")
	}
	if regexp.MustCompile(`\.(go|ts|js|mjs|cjs)$`).MatchString(filePath) && !contains(tags, "tests") {
		tags = append(tags, "code")
	}
	if strings.Contains(strings.ToLower(filePath), "migration") {
		tags = append(tags, "migration")
	}
	if regexp.MustCompile(`(?i)(auth|security|crypto|permission|oauth|jwt)`).MatchString(filePath) {
		tags = append(tags, "security")
	}
	if regexp.MustCompile(`(?i)(\.env|config\.|settings\.)`).MatchString(filePath) || strings.Contains(filePath, "/config/") {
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

func blastRadius(root string, files []gitx.ChangedFile, groups []FileGroup) BlastRadius {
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
	importers := findImporters(root, changed)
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

func findImporters(root string, changed map[string]struct{}) []string {
	if root == "" {
		return []string{}
	}
	found := map[string]struct{}{}
	_ = filepath.Walk(root, func(p string, info os.FileInfo, err error) error {
		if err != nil || info == nil {
			return nil
		}
		if info.IsDir() {
			base := info.Name()
			if base == ".git" || base == "node_modules" || base == "vendor" || base == "dist" {
				return filepath.SkipDir
			}
			return nil
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return nil
		}
		rel = globx.Normalize(rel)
		if _, skip := changed[rel]; skip {
			return nil
		}
		if !imports.IsCodeFile(rel) {
			return nil
		}
		raw, err := os.ReadFile(p)
		if err != nil {
			return nil
		}
		src := string(raw)
		for _, ref := range imports.Extract(rel, src) {
			resolved := globx.Normalize(imports.Resolve(rel, ref.Specifier))
			if matchesChanged(resolved, changed) || matchesChangedPackage(ref.Specifier, changed) {
				found[rel] = struct{}{}
				break
			}
		}
		return nil
	})
	out := make([]string, 0, len(found))
	for p := range found {
		out = append(out, p)
	}
	sort.Strings(out)
	return out
}

func matchesChanged(resolved string, changed map[string]struct{}) bool {
	if resolved == "" {
		return false
	}
	if _, ok := changed[resolved]; ok {
		return true
	}
	for changedPath := range changed {
		noExt := strings.TrimSuffix(changedPath, filepath.Ext(changedPath))
		if resolved == noExt || strings.HasSuffix(changedPath, "/"+resolved) || strings.HasPrefix(changedPath, resolved+".") {
			return true
		}
		if strings.TrimSuffix(resolved, filepath.Ext(resolved)) == noExt {
			return true
		}
	}
	return false
}

func matchesChangedPackage(specifier string, changed map[string]struct{}) bool {
	spec := strings.TrimPrefix(globx.Normalize(specifier), "./")
	for changedPath := range changed {
		if !imports.IsCodeFile(changedPath) {
			continue
		}
		dir := path.Dir(changedPath)
		if dir == "." {
			continue
		}
		if spec == dir || strings.HasSuffix(spec, "/"+dir) {
			return true
		}
	}
	return false
}

func classifyChange(in Input) string {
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
	if docsWordRE.MatchString(blob) {
		return "docs"
	}
	tags := map[string]int{}
	for _, f := range in.Files {
		for _, t := range classifyPath(f.Path) {
			tags[t]++
		}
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
	paths := make([]string, 0, len(files))
	for _, f := range files {
		paths = append(paths, f.Path)
	}
	if anyTag(paths, "schema") || anyTag(paths, "migration") {
		risks = append(risks, "Schema or migration files changed. Confirm rollout order and backward compatibility.")
	}
	if anyTag(paths, "security") {
		risks = append(risks, "Auth or security-related paths changed. Review access control and secret handling.")
	}
	if anyTag(paths, "config") {
		risks = append(risks, "Config or environment files changed. Confirm defaults and secret handling.")
	}
	if anyTag(paths, "public_api") {
		risks = append(risks, "Public API exports changed. Check callers and compatibility.")
	}
	if anyTag(paths, "dependencies") {
		risks = append(risks, "Dependency manifests or lockfiles changed. Check install reproducibility and licenses.")
	}
	if anyTag(paths, "ci") {
		risks = append(risks, "CI workflow files changed. Confirm permissions, secrets, and required checks.")
	}
	if len(files) >= 25 {
		risks = append(risks, "Large change set. Review module by module rather than as one blob.")
	}
	if radius.ImporterCount >= 8 {
		risks = append(risks, "High blast radius: many internal callers reference the changed files.")
	}
	if anyTag(paths, "ui") && !anyTag(paths, "tests") {
		risks = append(risks, "UI files changed without test files in the same pull request.")
	}
	if len(risks) == 0 {
		risks = append(risks, "No high-signal risk markers detected from paths alone. Still review behavior at the call sites.")
	}
	return risks
}

func reviewChecklist(files []gitx.ChangedFile, class string, radius BlastRadius) []string {
	items := []string{
		"Does the title and description match the actual diff?",
		"Are linked issues the right ones, and do they describe the user-facing problem?",
	}
	tags := map[string]struct{}{}
	for _, f := range files {
		for _, t := range classifyPath(f.Path) {
			tags[t] = struct{}{}
		}
	}
	if _, ok := tags["ui"]; ok {
		items = append(items, "Do visual or interaction changes match the intended states, including empty and error?")
	}
	if _, ok := tags["schema"]; ok {
		items = append(items, "Are schema changes documented and safe to apply on existing data?")
	}
	if _, ok := tags["security"]; ok {
		items = append(items, "Are authz checks still enforced on every changed path?")
	}
	if _, ok := tags["public_api"]; ok {
		items = append(items, "Do public API changes stay backward compatible, or is the break documented?")
	}
	if _, ok := tags["dependencies"]; ok {
		items = append(items, "Are new packages necessary, maintained, and license-compatible?")
	}
	if _, ok := tags["ci"]; ok {
		items = append(items, "Do workflow changes keep least-privilege permissions?")
	}
	if _, ok := tags["tests"]; !ok {
		items = append(items, "If behavior changed, where is the regression coverage?")
	} else {
		items = append(items, "Do the touched tests fail without the production change?")
	}
	if _, ok := tags["docs"]; ok {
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
	cleaned = multiNewlineRE.ReplaceAllString(cleaned, "\n\n")
	if utf8.RuneCountInString(cleaned) > 1200 {
		runes := []rune(cleaned)
		return string(runes[:1197]) + "..."
	}
	return cleaned
}

func Render(b Brief) string {
	var out strings.Builder
	out.WriteString("# PR brief\n\n")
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
	out.WriteString("### Key risk areas\n\n")
	for _, risk := range b.Risks {
		out.WriteString("- " + risk + "\n")
	}
	out.WriteString("\n### Review checklist\n\n")
	for _, item := range b.Checklist {
		out.WriteString("- [ ] " + item + "\n")
	}
	return out.String()
}

func anyTag(paths []string, tag string) bool {
	for _, p := range paths {
		if contains(classifyPath(p), tag) {
			return true
		}
	}
	return false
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
