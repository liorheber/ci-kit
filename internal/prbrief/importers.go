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
	"sync/atomic"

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
	symbols       *symbolMatcher
	fallbackScans atomic.Int64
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

	stemSet := make(map[string]struct{}, n)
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

		dir := path.Dir(changedPath)
		if dir != "." {
			if _, ok := idx.dirs[dir]; !ok {
				idx.dirs[dir] = struct{}{}
				idx.dirSuffixes.insert(dir)
			}
		}

		stem := strings.TrimSuffix(path.Base(changedPath), path.Ext(changedPath))
		if len(stem) >= 3 {
			stemSet[stem] = struct{}{}
		}
	}

	if len(stemSet) > 0 {
		stems := make([]string, 0, len(stemSet))
		for stem := range stemSet {
			stems = append(stems, stem)
		}
		sort.Strings(stems)

		patterns := make([]string, 0, len(stems)*6)
		for _, stem := range stems {
			exported := strings.ToUpper(stem[:1]) + stem[1:]
			patterns = append(patterns,
				"\""+stem,
				"'"+stem,
				"/"+stem,
				"."+exported,
				"<"+exported,
				" "+exported+"(",
			)
		}
		idx.symbols = newSymbolMatcher(patterns)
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
	if idx.symbols == nil {
		return false
	}
	idx.fallbackScans.Add(1)
	return idx.symbols.match(src)
}

func (idx *importerIndex) matchesChanged(resolved string) bool {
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
	spec := strings.TrimPrefix(specifier, "./")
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

// symbolMatcher is an immutable Aho-Corasick automaton for single-pass multi-pattern matching.
type symbolMatcher struct {
	rootNext [256]int32
	nodes    []acNode
}

type acNode struct {
	edges []acEdge
	fail  int32
	match bool
}

type acEdge struct {
	b    byte
	next int32
}

func newSymbolMatcher(patterns []string) *symbolMatcher {
	m := &symbolMatcher{
		nodes: make([]acNode, 1, len(patterns)*4+1),
	}

	for _, pat := range patterns {
		if pat == "" {
			continue
		}
		cur := int32(0)
		for i := 0; i < len(pat); i++ {
			b := pat[i]
			if cur == 0 {
				next := m.rootNext[b]
				if next == 0 {
					next = int32(len(m.nodes))
					m.nodes = append(m.nodes, acNode{})
					m.rootNext[b] = next
				}
				cur = next
				continue
			}
			next := m.findEdgeLinear(cur, b)
			if next == 0 {
				next = int32(len(m.nodes))
				m.nodes = append(m.nodes, acNode{})
				m.nodes[cur].edges = append(m.nodes[cur].edges, acEdge{b: b, next: next})
			}
			cur = next
		}
		m.nodes[cur].match = true
	}

	// Sort edges on each non-root node to allow binary search on high-fanout states.
	for i := 1; i < len(m.nodes); i++ {
		edges := m.nodes[i].edges
		if len(edges) > 8 {
			sort.Slice(edges, func(a, b int) bool {
				return edges[a].b < edges[b].b
			})
		}
	}

	// Build failure links via BFS starting from root's direct children.
	queue := make([]int32, 0, len(m.nodes))
	for _, child := range m.rootNext {
		if child != 0 {
			m.nodes[child].fail = 0
			queue = append(queue, child)
		}
	}

	for head := 0; head < len(queue); head++ {
		u := queue[head]
		for _, edge := range m.nodes[u].edges {
			v := edge.next
			f := m.nodes[u].fail
			for f != 0 && m.step(f, edge.b) == 0 {
				f = m.nodes[f].fail
			}
			var nextFail int32
			if f == 0 {
				nextFail = m.rootNext[edge.b]
			} else {
				nextFail = m.step(f, edge.b)
			}
			m.nodes[v].fail = nextFail
			if m.nodes[nextFail].match {
				m.nodes[v].match = true
			}
			queue = append(queue, v)
		}
	}

	return m
}

func (m *symbolMatcher) findEdgeLinear(state int32, b byte) int32 {
	for _, edge := range m.nodes[state].edges {
		if edge.b == b {
			return edge.next
		}
	}
	return 0
}

func (m *symbolMatcher) step(state int32, b byte) int32 {
	edges := m.nodes[state].edges
	if len(edges) <= 8 {
		for _, edge := range edges {
			if edge.b == b {
				return edge.next
			}
		}
		return 0
	}
	lo, hi := 0, len(edges)-1
	for lo <= hi {
		mid := (lo + hi) >> 1
		eb := edges[mid].b
		if eb == b {
			return edges[mid].next
		}
		if eb < b {
			lo = mid + 1
		} else {
			hi = mid - 1
		}
	}
	return 0
}

func (m *symbolMatcher) match(src string) bool {
	if m == nil || len(m.nodes) <= 1 || len(src) == 0 {
		return false
	}
	state := int32(0)
	for i := 0; i < len(src); i++ {
		b := src[i]
		if state == 0 {
			state = m.rootNext[b]
			if state == 0 {
				continue
			}
		} else {
			for state != 0 {
				if next := m.step(state, b); next != 0 {
					state = next
					break
				}
				state = m.nodes[state].fail
			}
			if state == 0 {
				state = m.rootNext[b]
			}
		}
		if m.nodes[state].match {
			return true
		}
	}
	return false
}
