package prove

import (
	"context"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/liorheber/ci-kit/internal/gitx"
)

// InputCheck is an advisory spelling check. A name can occur in an unrelated
// scope, or be supplied dynamically. Execution is the only binding check.
type InputCheck struct {
	Path     string `json:"path"`
	Function string `json:"function"`
	Calls    int    `json:"calls"`
	Base     string `json:"base"`
	Head     string `json:"head"`
}

var identifier = regexp.MustCompile("[\\p{L}\\p{M}\\p{N}_$]+")

// Read regular blobs directly, without checkout filters, imports or builds.
// Never include argument values or repository source in the preview.
func previewCalls(ctx context.Context, cwd, base, head string, calls []Case) ([]InputCheck, error) {
	type key struct{ path, name string }
	var checks []InputCheck
	indices := map[key]int{}
	var paths []string
	groups := map[string][]int{}
	add := func(k key) {
		if i, ok := indices[k]; ok {
			checks[i].Calls++
			return
		}
		if len(groups[k.path]) == 0 {
			paths = append(paths, k.path)
		}
		indices[k] = len(checks)
		groups[k.path] = append(groups[k.path], len(checks))
		checks = append(checks, InputCheck{k.path, k.name, 1, "unknown", "unknown"})
	}
	for _, c := range calls {
		add(key{c.Path, c.Function})
		for _, step := range c.Setup {
			add(key{c.Path, step.Function})
		}
	}
	remaining := 16 << 20
	for _, path := range paths[:min(len(paths), 128)] {
		for side, rev := range []string{base, head} {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			if remaining <= 0 {
				return checks, nil
			}
			entry, err := gitx.Run(cwd, "--literal-pathspecs", "ls-tree", "-lz", rev, "--", path)
			if err != nil {
				return nil, err
			}
			header, found, _ := strings.Cut(entry, "\t")
			meta := strings.Fields(header)
			state := "missing_path"
			var seen map[string]bool
			if len(meta) == 4 && (meta[0] == "100644" || meta[0] == "100755") && strings.TrimSuffix(found, "\x00") == path {
				size, err := strconv.Atoi(meta[3])
				if err != nil || size < 0 || size > min(remaining, 1<<20) {
					continue
				}
				remaining -= size
				src, err := gitx.Run(cwd, "cat-file", "blob", meta[2])
				if err != nil {
					return nil, err
				}
				seen = make(map[string]bool)
				for _, word := range identifier.FindAllString(src, -1) {
					seen[word] = true
				}
				state = "name_unseen"
			}
			for _, i := range groups[path] {
				row := &checks[i]
				name := row.Function[strings.LastIndex(row.Function, ".")+1:]
				result := state
				if seen[name] {
					result = "name_seen"
				} else if seen != nil && name == "default" && filepath.Ext(path) != ".py" && filepath.Ext(path) != ".go" && filepath.Ext(path) != ".java" {
					// CommonJS default exports need not contain this word.
					result = "unknown"
				}
				if side == 0 {
					row.Base = result
				} else {
					row.Head = result
				}
			}
		}
	}
	return checks, nil
}
