package prbrief

import (
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"

	"github.com/liorheber/ci-kit/internal/globx"
	"github.com/liorheber/ci-kit/internal/imports"
)

const maxImporterWorkers = 16

type candidateFile struct {
	abs string
	rel string
}

type importerIndex struct {
	exact         map[string]struct{}
	noExt         map[string]struct{}
	slashSuffixes map[string]struct{}
	dotPrefixes   map[string]struct{}
	dirs          map[string]struct{}
	dirSuffixes   *suffixTrie
}

func findImporters(root string, changed map[string]struct{}) []string {
	if root == "" || len(changed) == 0 {
		return []string{}
	}
	return newImporterIndex(changed).findImporters(root)
}

func newImporterIndex(changed map[string]struct{}) *importerIndex {
	n := len(changed)
	idx := &importerIndex{
		exact:         changed,
		noExt:         make(map[string]struct{}, n),
		slashSuffixes: make(map[string]struct{}, n*2),
		dotPrefixes:   make(map[string]struct{}, n),
		dirs:          make(map[string]struct{}, n),
		dirSuffixes:   newSuffixTrie(),
	}

	for changedPath := range changed {
		noExt := strings.TrimSuffix(changedPath, filepath.Ext(changedPath))
		idx.noExt[noExt] = struct{}{}

		for i := 0; i < len(changedPath); i++ {
			switch changedPath[i] {
			case '/':
				idx.slashSuffixes[changedPath[i+1:]] = struct{}{}
			case '.':
				idx.dotPrefixes[changedPath[:i]] = struct{}{}
			}
		}

		if !imports.IsCodeFile(changedPath) {
			continue
		}
		dir := path.Dir(changedPath)
		if dir != "." {
			if _, ok := idx.dirs[dir]; !ok {
				idx.dirs[dir] = struct{}{}
				idx.dirSuffixes.insert("/" + dir)
			}
		}
	}

	return idx
}

func (idx *importerIndex) findImporters(root string) []string {
	if root == "" || len(idx.exact) == 0 {
		return []string{}
	}

	workers := runtime.GOMAXPROCS(0)
	if workers < 1 {
		workers = 1
	}
	if workers > maxImporterWorkers {
		workers = maxImporterWorkers
	}

	resolver := imports.NewResolver(root)
	jobs := make(chan candidateFile, workers*4)
	results := make([][]string, workers)

	var wg sync.WaitGroup
	wg.Add(workers)
	for w := 0; w < workers; w++ {
		workerID := w
		go func() {
			defer wg.Done()
			var matched []string
			for job := range jobs {
				raw, err := os.ReadFile(job.abs)
				if err != nil {
					continue
				}
				if idx.matchesFile(job.rel, string(raw), resolver) {
					matched = append(matched, job.rel)
				}
			}
			results[workerID] = matched
		}()
	}

	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d == nil {
			return nil
		}
		if d.IsDir() {
			base := d.Name()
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
		if _, skip := idx.exact[rel]; skip {
			return nil
		}
		if !d.Type().IsRegular() || !imports.IsCodeFile(rel) {
			return nil
		}
		jobs <- candidateFile{abs: p, rel: rel}
		return nil
	})

	close(jobs)
	wg.Wait()

	found := map[string]struct{}{}
	for _, list := range results {
		for _, rel := range list {
			found[rel] = struct{}{}
		}
	}
	out := make([]string, 0, len(found))
	for p := range found {
		out = append(out, p)
	}
	sort.Strings(out)
	return out
}

func (idx *importerIndex) matchesFile(rel, src string, resolver *imports.Resolver) bool {
	return idx.matchesRefs(rel, imports.Extract(rel, src), src, resolver)
}

func (idx *importerIndex) matchesRefs(rel string, refs []imports.Ref, src string, resolver *imports.Resolver) bool {
	for _, ref := range refs {
		if idx.matchesChangedPackage(ref.Specifier) {
			return true
		}
		targets, _ := resolver.Resolve(rel, ref.Specifier)
		for _, target := range targets {
			resolved := globx.Normalize(target)
			if idx.matchesChanged(resolved) {
				return true
			}
		}
	}
	return false
}

func (idx *importerIndex) matchesChanged(resolved string) bool {
	if resolved == "" {
		return false
	}
	if _, ok := idx.exact[resolved]; ok {
		return true
	}
	if _, ok := idx.noExt[resolved]; ok {
		return true
	}
	if _, ok := idx.slashSuffixes[resolved]; ok {
		return true
	}
	if _, ok := idx.dotPrefixes[resolved]; ok {
		return true
	}
	resolvedNoExt := strings.TrimSuffix(resolved, filepath.Ext(resolved))
	if _, ok := idx.noExt[resolvedNoExt]; ok {
		return true
	}
	return false
}

func (idx *importerIndex) matchesChangedPackage(specifier string) bool {
	if len(idx.dirs) == 0 {
		return false
	}
	spec := strings.TrimPrefix(globx.Normalize(specifier), "./")
	if _, ok := idx.dirs[spec]; ok {
		return true
	}
	return idx.dirSuffixes.hasSuffix(spec)
}

// suffixTrie stores reversed directory strings so suffix checks run in O(len(spec)).
type suffixTrie struct {
	nodes []suffixTrieNode
}

type suffixTrieNode struct {
	children map[byte]int
	terminal bool
}

func newSuffixTrie() *suffixTrie {
	return &suffixTrie{
		nodes: make([]suffixTrieNode, 1),
	}
}

func (t *suffixTrie) insert(s string) {
	if s == "" {
		return
	}
	cur := 0
	for i := len(s) - 1; i >= 0; i-- {
		b := s[i]
		if t.nodes[cur].children == nil {
			t.nodes[cur].children = make(map[byte]int, 2)
		}
		next, ok := t.nodes[cur].children[b]
		if !ok {
			next = len(t.nodes)
			t.nodes = append(t.nodes, suffixTrieNode{})
			t.nodes[cur].children[b] = next
		}
		cur = next
	}
	t.nodes[cur].terminal = true
}

func (t *suffixTrie) hasSuffix(spec string) bool {
	cur := 0
	for i := len(spec) - 1; i >= 0; i-- {
		children := t.nodes[cur].children
		if children == nil {
			return false
		}
		next, ok := children[spec[i]]
		if !ok {
			return false
		}
		cur = next
		if t.nodes[cur].terminal {
			return true
		}
	}
	return false
}
