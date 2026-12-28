package prove

import (
	"path/filepath"
	"strings"
)

// Paths baked into results by the temporary checkout (cwd, __file__, import.meta.url)
// must not turn an unchanged function into a finding. Only replace this run's
// exact directory prefix, never arbitrary timestamps, IDs or absolute paths.
func normalizeRoots(root string, results []Outcome) {
	paths := []string{root}
	if resolved, err := filepath.EvalSymlinks(root); err == nil && resolved != root {
		paths = append([]string{resolved}, paths...)
	}
	var clean func(any) any
	clean = func(value any) any {
		switch v := value.(type) {
		case string:
			for _, p := range paths {
				v = strings.ReplaceAll(v, p, "<checkout>")
				if slash := filepath.ToSlash(p); slash != p {
					v = strings.ReplaceAll(v, slash, "<checkout>")
				}
			}
			return v
		case []any:
			for i, item := range v {
				v[i] = clean(item)
			}
		case map[string]any:
			m := make(map[string]any, len(v))
			for key, item := range v {
				m[clean(key).(string)] = clean(item)
			}
			return m
		}
		return value
	}
	for i := range results {
		results[i].Value = clean(results[i].Value)
		results[i].After = clean(results[i].After)
	}
}
