package prbrief

import (
	"bytes"
	"fmt"
	"io/fs"
	"os/exec"
	"path"
	"sort"
	"strconv"
	"strings"

	"github.com/liorheber/ci-kit/internal/gitx"
	"github.com/liorheber/ci-kit/internal/imports"
)

// Use the selected commit, even with a dirty worktree or a detached CI merge.
// Only regular blobs are read. Feeding object IDs to cat-file avoids interpreting
// paths as options or rev expressions. All source blobs use one batch.
func (i *impactIndex) scanHead(cwd, head string, visit func(string, string)) (limited bool, err error) {
	tree, err := gitx.Run(cwd, "ls-tree", "-rzl", "--full-tree", head)
	if err != nil {
		return false, err
	}
	// Index the blob IDs so extends chains never read dirty files, symlinks,
	// or paths outside the selected tree. Load only the requested configs.
	configs := map[string]string{}
	var ids strings.Builder
	var paths []string
	budget := 32 << 20
	for _, record := range strings.Split(tree, "\x00") {
		meta, name, ok := strings.Cut(record, "\t")
		if !ok || ignored(name) {
			continue
		}
		fields := strings.Fields(meta)
		if len(fields) != 4 || !strings.HasPrefix(fields[0], "100") {
			continue
		}
		size, err := strconv.Atoi(fields[3])
		if !imports.IsCodeFile(name) && path.Base(name) != "go.mod" {
			if err == nil && size <= 512<<10 {
				configs[name] = fields[2]
			} else {
				configs[name] = ""
			}
			continue
		}
		if err != nil || size > 512<<10 || size > budget {
			limited = true
			continue
		}
		budget -= size
		ids.WriteString(fields[2] + "\n")
		paths = append(paths, name)
	}
	if len(paths) == 0 {
		return limited, nil
	}
	i.resolver = imports.NewResolverFromReader(func(name string) ([]byte, error) {
		id, ok := configs[name]
		if !ok {
			return nil, fs.ErrNotExist
		}
		if id == "" {
			limited = true
			return nil, fs.ErrInvalid
		}
		raw, err := gitx.Run(cwd, "cat-file", "blob", id)
		if err != nil {
			limited = true
		}
		return []byte(raw), err
	})
	cmd := exec.Command("git", "cat-file", "--batch=%(objectsize)")
	cmd.Dir, cmd.Stdin = cwd, strings.NewReader(ids.String())
	data, err := cmd.Output()
	if err != nil {
		return false, fmt.Errorf("read head blobs: %w", err)
	}
	for _, name := range paths {
		header, rest, ok := bytes.Cut(data, []byte("\n"))
		size, err := strconv.Atoi(string(header))
		if !ok || err != nil || size < 0 || size >= len(rest) {
			return false, fmt.Errorf("invalid git blob for %q", name)
		}
		visit(name, string(rest[:size]))
		data = rest[size+1:]
	}
	return limited, nil
}

func ignored(name string) bool {
	for _, dir := range strings.Split(path.Dir(name), "/") {
		switch dir {
		case "node_modules", "vendor", "dist":
			return true
		}
	}
	return false
}

type Reference struct {
	Symbol    string          `json:"symbol,omitempty"`
	Assertion string          `json:"assertion,omitempty"`
	Path      string          `json:"path"`
	Line      int             `json:"line,omitempty"`
	URL       string          `json:"url,omitempty"`
	Kind      string          `json:"kind"`
	Status    gitx.FileStatus `json:"status"`
}

// Separate broad, legacy importer guesses (including symbol matches) from
// the narrower direct references used to recommend a review order.
type impactIndex struct {
	goFacts   goEvidence
	resolver  *imports.Resolver
	changed   map[string]gitx.FileStatus
	modules   map[string][]string
	packages  map[string][]string
	refs      map[string][]Reference
	importers []string
	limited   bool
}

func stem(name string) string { return strings.TrimSuffix(name, path.Ext(name)) }

func impact(cwd, head string, files []gitx.ChangedFile) (*impactIndex, error) {
	i := &impactIndex{
		changed: map[string]gitx.FileStatus{}, modules: map[string][]string{}, packages: map[string][]string{},
		refs: map[string][]Reference{}, importers: []string{},
	}
	changed := map[string]struct{}{}
	for _, f := range files {
		changed[f.Path] = struct{}{}
		i.changed[f.Path] = f.Status
		if !imports.IsCodeFile(f.Path) || isTest(f.Path) {
			continue
		}
		i.modules[stem(f.Path)] = append(i.modules[stem(f.Path)], f.Path)
		if path.Ext(f.Path) == ".go" {
			dir := path.Dir(f.Path)
			i.packages[dir] = append(i.packages[dir], f.Path)
		} else if path.Base(stem(f.Path)) == "index" {
			dir := path.Dir(f.Path)
			i.modules[dir] = append(i.modules[dir], f.Path)
		}
	}
	if len(changed) == 0 {
		return i, nil
	}
	idx := newImporterIndex(changed)
	// A caller can sort before its go.mod in the tree. Save its imports until
	// we have indexed all module roots at the selected commit.
	modules := map[string]string{}
	goRefs := map[string][]imports.Ref{}
	limited, err := i.scanHead(cwd, head, func(name, src string) {
		if path.Base(name) == "go.mod" {
			modules[path.Dir(name)] = moduleName(src)
			return
		}
		refs := imports.Extract(name, src)
		if path.Ext(name) == ".go" {
			if _, ok := changed[name]; ok {
				i.goFacts.index(name, src)
			}
			goRefs[name] = refs
			return
		}
		if _, ok := changed[name]; !ok && idx.matchesRefs(name, refs, src, i.resolver) {
			i.importers = append(i.importers, name)
		}
		var examples map[string]assertion
		if isTest(name) {
			examples = assertions(src)
		}
		i.record(name, refs, examples)
	})
	i.packages = packagePaths(i.packages, modules)
	goPaths := make([]string, 0, len(goRefs))
	for name := range goRefs {
		goPaths = append(goPaths, name)
	}
	sort.Strings(goPaths)
	for _, name := range goPaths {
		refs := goRefs[name]
		i.record(name, refs, nil)
		if _, ok := changed[name]; ok {
			continue
		}
		for _, ref := range refs {
			if len(i.packages[ref.Specifier]) > 0 {
				i.importers = append(i.importers, name)
				break
			}
		}
	}
	i.limited = i.limited || limited
	for _, f := range files {
		if isTest(f.Path) && f.Status == gitx.StatusDeleted {
			i.record(f.Path, nil, nil)
		}
	}
	sort.Strings(i.importers)
	return i, err
}

func moduleName(src string) string {
	var name string
	for _, line := range strings.Split(src, "\n") {
		line, _, _ = strings.Cut(line, "//")
		fields := strings.Fields(line)
		if len(fields) == 0 || fields[0] != "module" {
			continue
		}
		if len(fields) != 2 || name != "" {
			return ""
		}
		name = fields[1]
		if strings.HasPrefix(name, "\"") || strings.HasPrefix(name, "`") {
			var err error
			if name, err = strconv.Unquote(name); err != nil {
				return ""
			}
		}
	}
	return name
}

// packagePaths resolves a directory against its closest module boundary.
// Missing or duplicate modules cannot establish a package edge.
func packagePaths(dirs map[string][]string, modules map[string]string) map[string][]string {
	count := map[string]int{}
	for _, module := range modules {
		count[module]++
	}
	out := map[string][]string{}
	ambiguous := map[string]bool{}
	for dir, files := range dirs {
		for root := dir; ; root = path.Dir(root) {
			if module, ok := modules[root]; ok {
				if module != "" && count[module] == 1 {
					spec := path.Join(module, strings.TrimPrefix(dir, root+"/"))
					if dir == root {
						spec = module
					}
					if _, exists := out[spec]; exists {
						ambiguous[spec] = true
					}
					out[spec] = files
				}
				break
			}
			if root == "." {
				break
			}
		}
	}
	for spec := range ambiguous {
		delete(out, spec)
	}
	return out
}

func (i *impactIndex) record(name string, refs []imports.Ref, examples map[string]assertion) {
	status := i.changed[name]
	if status == "" {
		status = "unchanged"
	}
	seen := map[string]bool{}
	add := func(targets []string, kind string, line int, example assertion) {
		if example.line > 0 {
			line = example.line
		}
		for _, target := range targets {
			if seen[target] || target == name {
				continue
			}
			seen[target] = true
			if len(i.refs[target]) >= 200 {
				i.limited = true
				continue
			}
			i.refs[target] = append(i.refs[target], Reference{Path: name, Line: line, Kind: kind, Status: status, Assertion: example.text})
		}
	}
	for _, ref := range refs {
		if path.Ext(name) == ".go" {
			add(i.packages[ref.Specifier], "package", ref.Line, assertion{})
			continue
		}
		targets, local := i.resolver.Resolve(name, ref.Specifier)
		if !local {
			continue
		}
		for _, target := range targets {
			if imports.IsCodeFile(target) {
				target = stem(target)
			}
			add(i.modules[target], "import", ref.Line, examples[ref.Specifier])
		}
	}
	if isTest(name) {
		base := stem(name)
		for _, suffix := range []string{"_test", ".spec", ".test"} {
			base = strings.TrimSuffix(base, suffix)
		}
		if path.Base(path.Dir(base)) == "__tests__" {
			base = path.Join(path.Dir(path.Dir(base)), path.Base(base))
		}
		add(i.modules[base], "paired", 0, assertion{})
	}
}
