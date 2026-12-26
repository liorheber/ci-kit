package prbrief

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"sync"
	"testing"

	"github.com/liorheber/ci-kit/internal/gitx"
	"github.com/liorheber/ci-kit/internal/globx"
	"github.com/liorheber/ci-kit/internal/imports"
)

// baselineFindImporters mirrors the pre-optimization implementation to verify
// exact behavioral equivalence across all matching rules and languages.
func baselineFindImporters(root string, changed map[string]struct{}) []string {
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
			if baselineMatchesChanged(resolved, changed) || baselineMatchesChangedPackage(ref.Specifier, changed) {
				found[rel] = struct{}{}
				break
			}
		}
		if _, ok := found[rel]; ok {
			return nil
		}
		for changedPath := range changed {
			stem := strings.TrimSuffix(path.Base(changedPath), path.Ext(changedPath))
			if len(stem) >= 3 && baselineReferencesSymbol(src, stem) {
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

func baselineMatchesChanged(resolved string, changed map[string]struct{}) bool {
	if _, ok := changed[resolved]; ok {
		return true
	}
	for p := range changed {
		noExt := strings.TrimSuffix(p, filepath.Ext(p))
		if resolved == noExt || strings.HasSuffix(p, "/"+resolved) || strings.HasPrefix(p, resolved+".") {
			return true
		}
		if strings.TrimSuffix(resolved, filepath.Ext(resolved)) == noExt {
			return true
		}
	}
	return false
}

func baselineMatchesChangedPackage(specifier string, changed map[string]struct{}) bool {
	spec := strings.TrimPrefix(specifier, "./")
	for changedPath := range changed {
		dir := path.Dir(changedPath)
		if dir == "." {
			continue
		}
		if spec == dir || strings.HasSuffix(spec, "/"+dir) || strings.HasSuffix(spec, dir) {
			return true
		}
	}
	return false
}

func baselineReferencesSymbol(src, stem string) bool {
	if strings.Contains(src, "\""+stem) || strings.Contains(src, "'"+stem) || strings.Contains(src, "/"+stem) {
		return true
	}
	exported := stem
	if exported != "" {
		exported = strings.ToUpper(exported[:1]) + exported[1:]
	}
	return strings.Contains(src, "."+exported) || strings.Contains(src, "<"+exported) || strings.Contains(src, " "+exported+"(")
}

func TestFindImportersEarlyReturns(t *testing.T) {
	got := findImporters("", map[string]struct{}{"src/a.go": {}})
	if got == nil || len(got) != 0 {
		t.Fatalf("empty root: got %#v, want empty non-nil slice", got)
	}

	root := t.TempDir()
	mustWrite(t, filepath.Join(root, "src/a.go"), "package src\n")
	got = findImporters(root, map[string]struct{}{})
	if got == nil || len(got) != 0 {
		t.Fatalf("empty changed: got %#v, want empty non-nil slice", got)
	}
}

func TestFindImportersEquivalenceMultiLanguage(t *testing.T) {
	root := t.TempDir()

	// Changed target files across Go, TS, JS, Vue, Svelte, and root-level files.
	changedFiles := map[string]string{
		"internal/auth/session.go":     "package auth\nfunc Session() {}\n",
		"internal/auth/token.go":       "package auth\nfunc Token() {}\n", // duplicate dir
		"auth/legacy.go":               "package auth\n",
		"src/utils/helper.ts":          "export function helper() {}\n",
		"src/types/models.d.ts":        "export type Model = string;\n",
		"src/components/button.tsx":    "export function Button() { return null; }\n",
		"src/components/alpha.beta.ts": "export const x = 1;\n",
		"src/components/beta.ts":       "export const y = 2;\n", // overlapping suffix stem
		"src/widgets/card.vue":         "<script>export default {}</script>\n",
		"src/widgets/modal.svelte":     "<script>export let open = false;</script>\n",
		"src/short/ab.go":              "package short\n", // stem len < 3
		"rootfile.go":                  "package main\n",  // dir == "."
		"pkg/dup/widget.ts":            "export const w = 1;\n",
		"pkg/other/widget.ts":          "export const w = 2;\n", // duplicate stem
	}
	changed := make(map[string]struct{}, len(changedFiles))
	for rel, body := range changedFiles {
		mustWrite(t, filepath.Join(root, rel), body)
		changed[rel] = struct{}{}
	}

	// Unchanged files exercising every matching rule and non-matching cases.
	unchangedFiles := map[string]string{
		// Go package imports: exact, slash-suffix, and non-slash suffix.
		"entry/server/main.go":    "package main\nimport \"github.com/acme/repo/internal/auth\"\nfunc main() { _ = auth.Session }\n",
		"entry/exact/main.go":     "package main\nimport \"internal/auth\"\nfunc main() {}\n",
		"entry/nonslash/main.go":  "package main\nimport \"github.com/acme/myauth\"\nfunc main() {}\n",
		"entry/unrelated/main.go": "package main\nimport \"fmt\"\nfunc main() { fmt.Println(\"hello\") }\n",
		"entry/shortref/main.go":  "package main\nconst s = \"ab\"\nfunc main() { _ = s }\n",

		// JS/TS/JSX/TSX/Vue/Svelte imports: exact, no-ext, resolved-no-ext, slash-suffix, dot-prefix.
		"src/app/exact.ts":             "import '../utils/helper.ts';\n",
		"src/app/noext.ts":             "import { helper } from '../utils/helper';\n",
		"src/app/esm_js.ts":            "import { helper } from '../utils/helper.js';\n",
		"src/app/suffix.ts":            "import { helper } from 'utils/helper.ts';\n",
		"src/app/dotprefix.ts":         "import type { Model } from 'src/types/models';\n",
		"src/app/vue_caller.vue":       "<script>\nimport Card from '../widgets/card.vue'\n</script>\n",
		"src/app/svelte_caller.svelte": "<script>\nimport Modal from '../widgets/modal.svelte'\n</script>\n",

		// Six referencesSymbol fallback patterns (without matching imports).
		"src/sym/double_quote.js": "const name = \"widget_loader\";\n",
		"src/sym/single_quote.js": "const name = 'widget_loader';\n",
		"src/sym/slash.js":        "const url = '/widget/sub';\n",
		"src/sym/dot_exported.go": "package sym\nfunc f() { pkg.Button() }\n",
		"src/sym/jsx_tag.tsx":     "export const View = () => <Button />;\n",
		"src/sym/space_call.js":   "function run() { return Button(1); }\n",
		"src/sym/overlap.js":      "const x = '/alpha.beta';\n",
		"src/sym/root_stem.go":    "package sym\nfunc f() { x.Rootfile() }\n",

		// Non-matching files that look close to patterns.
		"src/nomatch/lower_dot.js":  "const v = obj.button;\n",
		"src/nomatch/no_paren.js":   "const v = Button;\n",
		"src/nomatch/readme.md":     "Mentions \"widget\" and <Button />.\n",
		".git/hooks/check.go":       "package hooks\nimport \"internal/auth\"\n",
		"node_modules/pkg/index.js": "const x = '<Button />';\n",
		"vendor/lib/lib.go":         "package lib\nimport \"internal/auth\"\n",
		"dist/bundle.js":            "const x = \"widget\";\n",
	}
	for rel, body := range unchangedFiles {
		mustWrite(t, filepath.Join(root, rel), body)
	}

	got := findImporters(root, changed)
	want := baselineFindImporters(root, changed)

	if !reflect.DeepEqual(got, want) {
		t.Fatalf("findImporters mismatch:\n got: %v\nwant: %v", got, want)
	}

	// Sanity check that key expected importers are actually present.
	expectedPresent := []string{
		"entry/server/main.go",
		"entry/exact/main.go",
		"entry/nonslash/main.go",
		"src/app/exact.ts",
		"src/app/noext.ts",
		"src/app/esm_js.ts",
		"src/app/suffix.ts",
		"src/app/dotprefix.ts",
		"src/app/vue_caller.vue",
		"src/app/svelte_caller.svelte",
		"src/sym/double_quote.js",
		"src/sym/single_quote.js",
		"src/sym/slash.js",
		"src/sym/dot_exported.go",
		"src/sym/jsx_tag.tsx",
		"src/sym/space_call.js",
		"src/sym/overlap.js",
		"src/sym/root_stem.go",
	}
	gotSet := make(map[string]struct{}, len(got))
	for _, p := range got {
		gotSet[p] = struct{}{}
	}
	for _, exp := range expectedPresent {
		if _, ok := gotSet[exp]; !ok {
			t.Errorf("expected importer %q to be detected, got %v", exp, got)
		}
	}
	for _, absent := range []string{
		"entry/unrelated/main.go",
		"entry/shortref/main.go",
		"src/nomatch/lower_dot.js",
		"src/nomatch/no_paren.js",
		"src/nomatch/readme.md",
		".git/hooks/check.go",
		"node_modules/pkg/index.js",
		"vendor/lib/lib.go",
		"dist/bundle.js",
	} {
		if _, ok := gotSet[absent]; ok {
			t.Errorf("did not expect %q in importers, got %v", absent, got)
		}
	}
}

func TestFindImportersConcurrentDeterministic(t *testing.T) {
	root := t.TempDir()
	changed := map[string]struct{}{}
	for i := 0; i < 20; i++ {
		rel := fmt.Sprintf("pkg/mod%02d/target_%02d.go", i%5, i)
		mustWrite(t, filepath.Join(root, rel), fmt.Sprintf("package mod%02d\nfunc Target_%02d() {}\n", i%5, i))
		changed[rel] = struct{}{}
	}
	for i := 0; i < 60; i++ {
		var body string
		switch i % 3 {
		case 0:
			body = fmt.Sprintf("package caller\nimport \"example.com/pkg/mod%02d\"\n", i%5)
		case 1:
			body = fmt.Sprintf("package caller\nfunc f() { x.Target_%02d() }\n", i%20)
		default:
			body = "package caller\nimport \"fmt\"\nfunc f() { fmt.Println(\"none\") }\n"
		}
		mustWrite(t, filepath.Join(root, fmt.Sprintf("callers/file_%02d.go", i)), body)
	}

	want := baselineFindImporters(root, changed)

	const runs = 12
	var wg sync.WaitGroup
	errs := make(chan string, runs)
	for r := 0; r < runs; r++ {
		wg.Add(1)
		go func(run int) {
			defer wg.Done()
			got := findImporters(root, changed)
			if !reflect.DeepEqual(got, want) {
				errs <- fmt.Sprintf("run %d mismatch: got %v, want %v", run, got, want)
			}
		}(r)
	}
	wg.Wait()
	close(errs)
	for msg := range errs {
		t.Fatal(msg)
	}
}

func TestFindImportersSinglePassFallbackRegression(t *testing.T) {
	root := t.TempDir()

	// Create 100 changed files with distinct stems of length >= 3.
	changed := make(map[string]struct{}, 100)
	for i := 0; i < 100; i++ {
		rel := fmt.Sprintf("changed/pkg%02d/symbol_%03d.go", i/10, i)
		mustWrite(t, filepath.Join(root, rel), fmt.Sprintf("package pkg%02d\n", i/10))
		changed[rel] = struct{}{}
	}

	// 20 unchanged files that match via imports (should perform 0 fallback scans).
	for i := 0; i < 20; i++ {
		rel := fmt.Sprintf("importers/imp_%02d.go", i)
		mustWrite(t, filepath.Join(root, rel), fmt.Sprintf("package importers\nimport \"example.com/changed/pkg%02d\"\n", i%10))
	}

	// 20 unchanged files that do NOT match via imports (should perform exactly 1 fallback scan each).
	for i := 0; i < 20; i++ {
		rel := fmt.Sprintf("other/file_%02d.go", i)
		mustWrite(t, filepath.Join(root, rel), "package other\nimport \"fmt\"\nfunc f() { fmt.Println(\"clean\") }\n")
	}

	idx := newImporterIndex(changed)
	got := idx.findImporters(root)
	if len(got) != 20 {
		t.Fatalf("expected 20 importers, got %d (%v)", len(got), got)
	}
	scans := idx.fallbackScans.Load()
	if scans != 20 {
		t.Fatalf("expected exactly 20 single-pass fallback scans (1 per non-import-matched file), got %d", scans)
	}
}

func TestFindImportersMultiLineTSAliasedGoAndNoFalseGoStrings(t *testing.T) {
	root := t.TempDir()
	mustWrite(t, filepath.Join(root, "tsconfig.json"), `{
  "compilerOptions": {
    "baseUrl": ".",
    "paths": {
      "@/*": ["src/*"]
    }
  }
}
`)
	mustWrite(t, filepath.Join(root, "src/core/engine.ts"), "export function runEngine() {}\n")
	mustWrite(t, filepath.Join(root, "internal/store/loader.go"), "package store\nfunc Load() {}\n")

	mustWrite(t, filepath.Join(root, "src/app/multiline.ts"), "import {\n  runEngine,\n} from '../core/engine'\nexport const x = runEngine\n")
	mustWrite(t, filepath.Join(root, "src/app/aliased.ts"), "import {\n  runEngine,\n} from '@/core/engine'\nexport const y = runEngine\n")
	mustWrite(t, filepath.Join(root, "cmd/worker/main.go"), "package main\n\nimport (\n\tst \"github.com/acme/project/internal/store\"\n)\n\nfunc main() { st.Load() }\n")
	mustWrite(t, filepath.Join(root, "cmd/unrelated/main.go"), "package main\n\nvar notes = []string{\n\t\"github.com/acme/project/internal/store\",\n}\n")

	brief := Analyze(Input{
		Title: "feat: update engine and store",
		Files: []gitx.ChangedFile{
			{Path: "src/core/engine.ts", Status: gitx.StatusModified},
			{Path: "internal/store/loader.go", Status: gitx.StatusModified},
		},
		Root: root,
	})
	want := []string{
		"cmd/worker/main.go",
		"src/app/aliased.ts",
		"src/app/multiline.ts",
	}
	if !reflect.DeepEqual(brief.BlastRadius.Importers, want) {
		t.Fatalf("BlastRadius.Importers:\n got: %#v\nwant: %#v", brief.BlastRadius.Importers, want)
	}
}

func buildBenchmarkRepo(tb testing.TB, fileCount int) (string, []string) {
	tb.Helper()
	root := tb.TempDir()
	// ~10KB body per file to mirror realistic Go source files and match the benchmark profile.
	filler := strings.Repeat("// filler comment line with ordinary identifiers alpha beta gamma delta\n", 130)
	paths := make([]string, 0, fileCount)
	for i := 0; i < fileCount; i++ {
		pkg := fmt.Sprintf("pkg%02d", i/10)
		rel := fmt.Sprintf("internal/%s/file_%03d.go", pkg, i)
		body := fmt.Sprintf("package %s\n\nimport \"fmt\"\n\nfunc Func%03d() { fmt.Println(%d) }\n%s", pkg, i, i, filler)
		full := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			tb.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
			tb.Fatal(err)
		}
		paths = append(paths, rel)
	}
	return root, paths
}

func BenchmarkAnalyze500Files(b *testing.B) {
	root, paths := buildBenchmarkRepo(b, 500)
	for _, changedCount := range []int{1, 100} {
		b.Run(fmt.Sprintf("changed=%d", changedCount), func(b *testing.B) {
			files := make([]gitx.ChangedFile, 0, changedCount)
			for i := 0; i < changedCount; i++ {
				files = append(files, gitx.ChangedFile{
					Path:   paths[i],
					Status: gitx.StatusModified,
				})
			}
			in := Input{
				Title:   "perf: benchmark importer discovery",
				Body:    "Benchmarking prbrief.Analyze across 500 files.",
				Author:  "bench",
				BaseRef: "main",
				HeadRef: "bench",
				Files:   files,
				Root:    root,
			}
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				_ = Analyze(in)
			}
		})
	}
}
