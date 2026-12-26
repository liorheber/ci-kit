package imports

import (
	"encoding/json"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
)

type pathRule struct {
	pattern  string
	prefix   string
	suffix   string
	wildcard bool
	targets  []string
}

// Resolver resolves relative imports and TypeScript/JavaScript path aliases
// configured via tsconfig.json or jsconfig.json.
type Resolver struct {
	hasBaseURL bool
	baseDir    string
	rules      []pathRule
}

type rawTSConfig struct {
	Extends         string `json:"extends"`
	CompilerOptions struct {
		BaseURL string              `json:"baseUrl"`
		Paths   map[string][]string `json:"paths"`
	} `json:"compilerOptions"`
}

// NewResolver loads tsconfig.json or jsconfig.json from root (if present) and
// returns a Resolver capable of resolving relative and aliased imports.
func NewResolver(root string) *Resolver {
	if root == "" {
		return &Resolver{}
	}
	return NewResolverFromReader(func(name string) ([]byte, error) {
		if filepath.IsAbs(name) {
			return os.ReadFile(name)
		}
		return os.ReadFile(filepath.Join(root, filepath.FromSlash(name)))
	})
}

// NewResolverFromReader loads both the root config and any inherited configs
// through read. A reader for a Git tree can reject paths outside that tree.
func NewResolverFromReader(read func(string) ([]byte, error)) *Resolver {
	r := &Resolver{}
	for _, name := range []string{"tsconfig.json", "jsconfig.json"} {
		if raw, err := read(name); err == nil {
			baseDir, hasBaseURL, rawPaths := loadTSConfigFile(read, name, raw, map[string]struct{}{})
			r.baseDir = baseDir
			r.hasBaseURL = hasBaseURL
			r.rules = compilePathRules(baseDir, rawPaths)
			break
		}
	}
	return r
}

func loadTSConfigFile(read func(string) ([]byte, error), name string, raw []byte, visited map[string]struct{}) (string, bool, map[string][]string) {
	if _, seen := visited[name]; seen || len(visited) > 5 {
		return ".", false, nil
	}
	visited[name] = struct{}{}

	var cfg rawTSConfig
	if err := json.Unmarshal([]byte(stripJSONC(string(raw))), &cfg); err != nil {
		return ".", false, nil
	}

	var baseDir string
	var hasBaseURL bool
	paths := map[string][]string{}

	if cfg.Extends != "" && (strings.HasPrefix(cfg.Extends, ".") || strings.HasPrefix(cfg.Extends, "/")) {
		parentPath := cfg.Extends
		if !path.IsAbs(parentPath) {
			parentPath = path.Join(path.Dir(name), parentPath)
		}
		parent, err := read(parentPath)
		if err != nil && !strings.HasSuffix(parentPath, ".json") {
			parentPath += ".json"
			parent, err = read(parentPath)
		}
		if err == nil {
			baseDir, hasBaseURL, paths = loadTSConfigFile(read, parentPath, parent, visited)
			if paths == nil {
				paths = map[string][]string{}
			}
		}
	}

	cfgDirRel := path.Dir(name)
	if cfg.CompilerOptions.BaseURL != "" {
		baseDir = joinRepoPath(cfgDirRel, cfg.CompilerOptions.BaseURL)
		hasBaseURL = true
	} else if baseDir == "" {
		baseDir = cfgDirRel
	}

	for pattern, targets := range cfg.CompilerOptions.Paths {
		paths[pattern] = append([]string{}, targets...)
	}

	return baseDir, hasBaseURL, paths
}

func compilePathRules(baseDir string, rawPaths map[string][]string) []pathRule {
	if len(rawPaths) == 0 {
		return nil
	}
	rules := make([]pathRule, 0, len(rawPaths))
	for pattern, targets := range rawPaths {
		if len(targets) == 0 {
			continue
		}
		resolvedTargets := make([]string, 0, len(targets))
		for _, t := range targets {
			if t == "" {
				continue
			}
			resolvedTargets = append(resolvedTargets, joinRepoPath(baseDir, t))
		}
		if len(resolvedTargets) == 0 {
			continue
		}
		star := strings.IndexByte(pattern, '*')
		if star >= 0 {
			rules = append(rules, pathRule{
				pattern:  pattern,
				prefix:   pattern[:star],
				suffix:   pattern[star+1:],
				wildcard: true,
				targets:  resolvedTargets,
			})
		} else {
			rules = append(rules, pathRule{
				pattern:  pattern,
				wildcard: false,
				targets:  resolvedTargets,
			})
		}
	}
	// Exact matches first, then longest prefix, then longest suffix, then lexicographical.
	sort.Slice(rules, func(i, j int) bool {
		if rules[i].wildcard != rules[j].wildcard {
			return !rules[i].wildcard
		}
		if len(rules[i].prefix) != len(rules[j].prefix) {
			return len(rules[i].prefix) > len(rules[j].prefix)
		}
		if len(rules[i].suffix) != len(rules[j].suffix) {
			return len(rules[i].suffix) > len(rules[j].suffix)
		}
		return rules[i].pattern < rules[j].pattern
	})
	return rules
}

// Resolve resolves specifier imported from fromFile into one or more
// repo-relative candidate paths and reports whether the specifier was local
// (relative or matched via tsconfig/jsconfig paths/baseUrl).
func (r *Resolver) Resolve(fromFile, specifier string) ([]string, bool) {
	if specifier == "" {
		return nil, false
	}
	if IsRelative(specifier) {
		return []string{Resolve(fromFile, specifier)}, true
	}
	if strings.Contains(specifier, "://") {
		return []string{specifier}, false
	}
	if r != nil {
		for _, rule := range r.rules {
			if !rule.wildcard {
				if specifier == rule.pattern {
					out := make([]string, 0, len(rule.targets))
					for _, t := range rule.targets {
						out = append(out, path.Clean(t))
					}
					return out, true
				}
				continue
			}
			if len(specifier) >= len(rule.prefix)+len(rule.suffix) &&
				strings.HasPrefix(specifier, rule.prefix) &&
				strings.HasSuffix(specifier, rule.suffix) {
				matched := specifier[len(rule.prefix) : len(specifier)-len(rule.suffix)]
				out := make([]string, 0, len(rule.targets))
				for _, t := range rule.targets {
					replaced := strings.Replace(t, "*", matched, 1)
					out = append(out, path.Clean(replaced))
				}
				return out, true
			}
		}
		if r.hasBaseURL {
			return []string{joinRepoPath(r.baseDir, specifier)}, true
		}
	}
	return []string{specifier}, false
}

func joinRepoPath(baseDir, target string) string {
	cleanTarget := strings.ReplaceAll(target, "\\", "/")
	if baseDir == "" || baseDir == "." {
		return path.Clean(cleanTarget)
	}
	return path.Clean(path.Join(baseDir, cleanTarget))
}

// stripJSONC removes // and /* */ comments and trailing commas before } or ]
// while preserving double-quoted JSON string literals.
func stripJSONC(src string) string {
	var noComments strings.Builder
	noComments.Grow(len(src))
	i := 0
	inString := false
	for i < len(src) {
		ch := src[i]
		if inString {
			noComments.WriteByte(ch)
			if ch == '\\' && i+1 < len(src) {
				noComments.WriteByte(src[i+1])
				i += 2
				continue
			}
			if ch == '"' {
				inString = false
			}
			i++
			continue
		}
		if ch == '"' {
			inString = true
			noComments.WriteByte(ch)
			i++
			continue
		}
		if ch == '/' && i+1 < len(src) && src[i+1] == '/' {
			i += 2
			for i < len(src) && src[i] != '\n' {
				i++
			}
			continue
		}
		if ch == '/' && i+1 < len(src) && src[i+1] == '*' {
			i += 2
			for i+1 < len(src) && !(src[i] == '*' && src[i+1] == '/') {
				i++
			}
			if i+1 < len(src) {
				i += 2
			}
			continue
		}
		noComments.WriteByte(ch)
		i++
	}

	s := noComments.String()
	var out strings.Builder
	out.Grow(len(s))
	inString = false
	for i := 0; i < len(s); i++ {
		ch := s[i]
		if inString {
			out.WriteByte(ch)
			if ch == '\\' && i+1 < len(s) {
				out.WriteByte(s[i+1])
				i++
				continue
			}
			if ch == '"' {
				inString = false
			}
			continue
		}
		if ch == '"' {
			inString = true
			out.WriteByte(ch)
			continue
		}
		if ch == ',' {
			j := i + 1
			for j < len(s) && (s[j] == ' ' || s[j] == '\t' || s[j] == '\n' || s[j] == '\r') {
				j++
			}
			if j < len(s) && (s[j] == '}' || s[j] == ']') {
				continue
			}
		}
		out.WriteByte(ch)
	}
	return out.String()
}
