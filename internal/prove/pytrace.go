package prove

import (
	"context"
	"path/filepath"
	"slices"
	"sort"
)

// LineCoverage lists observed changed lines on either side. A blank list
// can include non-executable edits, code loaded before a call and untested paths.
type LineCoverage struct {
	VerifiedCaller *CallerEvidence `json:"verified_caller,omitempty"`
	Path           string          `json:"path"`
	Base           []int           `json:"base"`
	Head           []int           `json:"head"`
}

// CallerEvidence identifies the call that reached a target in both revisions.
// The traced and ordinary results must match.
type CallerEvidence struct {
	Path     string `json:"path"`
	Function string `json:"function"`
}

// LineHit is a compact [file index, line number] pair on the adapter wire.
// It stays off the public Outcome so coverage cannot cause a difference.
type LineHit [2]int

type traceFile struct {
	Path   string   `json:"path"`
	Ranges [][2]int `json:"ranges"` // sorted, disjoint [first, past last)
}

type lineTraceKey struct{}
type lineTrace struct {
	roots   [2]string
	files   [2][]traceFile
	seen    [2]map[LineHit]bool
	checked map[string]*CallerEvidence
}

func plainJS(path string) bool {
	switch filepath.Ext(path) {
	case ".js", ".cjs", ".mjs":
		return true
	}
	return false
}

func withLineTrace(ctx context.Context, roots [2]string, edits []Edit, explore bool) context.Context {
	trace := &lineTrace{roots: roots}
	indices := make(map[string]int)
	for _, edit := range edits {
		if filepath.Ext(edit.Path) != ".py" && !(explore && plainJS(edit.Path)) {
			continue
		}
		index, ok := indices[edit.Path]
		if !ok {
			index = len(indices)
			indices[edit.Path] = index
			for side := range roots {
				trace.files[side] = append(trace.files[side], traceFile{Path: edit.Path})
			}
		}
		for side := range roots {
			start, count := edit.BaseStart, edit.BaseCount
			if side == 1 {
				start, count = edit.HeadStart, edit.HeadCount
			}
			if count > 0 {
				file := &trace.files[side][index]
				file.Ranges = append(file.Ranges, [2]int{start, start + count})
				if trace.seen[side] == nil {
					trace.seen[side] = make(map[LineHit]bool)
				}
			}
		}
	}
	if len(indices) == 0 {
		return ctx
	}
	return context.WithValue(ctx, lineTraceKey{}, trace)
}

// Confirm differences with normal interpreter behavior. Code that inspects
// tracing state or relies on timing must reproduce without instrumentation.
func withoutLineTrace(ctx context.Context) context.Context {
	if _, ok := ctx.Value(lineTraceKey{}).(*lineTrace); ok {
		return context.WithValue(ctx, lineTraceKey{}, false)
	}
	return ctx
}

func lineTraceRequest(ctx context.Context, root string) []traceFile {
	return adapterTraceRequest(ctx, root, false)
}

func jsLineTraceRequest(ctx context.Context, root string) []traceFile {
	return adapterTraceRequest(ctx, root, true)
}

// Preserve global indices in mixed projects without sending other adapters'
// paths or ranges. A missing side of a pure insertion needs no tracing.
func adapterTraceRequest(ctx context.Context, root string, js bool) []traceFile {
	if trace, ok := ctx.Value(lineTraceKey{}).(*lineTrace); ok {
		for side, path := range trace.roots {
			if path == root && trace.seen[side] != nil {
				var files []traceFile
				for i, file := range trace.files[side] {
					if len(file.Ranges) > 0 && plainJS(file.Path) == js {
						if files == nil {
							files = make([]traceFile, len(trace.files[side]))
						}
						files[i] = file
					}
				}
				return files
			}
		}
	}
	return nil
}

// Only the comparison loop updates the sets, after a pair is accepted. Do
// not count rejected probes, unsupported outcomes or unconfirmed differences.
func collectLineHits(ctx context.Context, before, after Outcome, js bool) (fresh bool) {
	trace, ok := ctx.Value(lineTraceKey{}).(*lineTrace)
	if !ok {
		return
	}
	for side, outcome := range [2]Outcome{before, after} {
		for _, hit := range outcome.lines {
			index, line := hit[0], hit[1]
			if index < 0 || index >= len(trace.files[side]) || trace.seen[side][hit] {
				continue
			}
			// The guest is untrusted. Never accept line numbers outside the
			// specified hunks, or allow it to choose arbitrary paths.
			file := trace.files[side][index]
			if plainJS(file.Path) != js {
				continue
			}
			ranges := file.Ranges
			i := sort.Search(len(ranges), func(i int) bool { return ranges[i][1] > line })
			if i < len(ranges) && ranges[i][0] <= line {
				fresh = true
				trace.seen[side][hit] = true
			}
		}
	}
	return fresh
}

func lineCoverage(ctx context.Context) []LineCoverage {
	trace, ok := ctx.Value(lineTraceKey{}).(*lineTrace)
	if !ok {
		return nil
	}
	result := make([]LineCoverage, len(trace.files[0]))
	for i, file := range trace.files[0] {
		result[i] = LineCoverage{Path: file.Path, Base: []int{}, Head: []int{}, VerifiedCaller: trace.checked[file.Path]}
	}
	for hit := range trace.seen[0] {
		result[hit[0]].Base = append(result[hit[0]].Base, hit[1])
	}
	for hit := range trace.seen[1] {
		result[hit[0]].Head = append(result[hit[0]].Head, hit[1])
	}
	for _, file := range result {
		sort.Ints(file.Base)
		sort.Ints(file.Head)
	}
	return result
}

// An indirect export can exercise an edited helper. Do not infer this from
// aggregate line coverage, which may combine unrelated inputs or revisions.
func (trace *lineTrace) coveredByPair(path string, before, after Outcome) bool {
	for i, file := range trace.files[0] {
		if file.Path != path {
			continue
		}
		for side, out := range [2]Outcome{before, after} {
			ranges := trace.files[side][i].Ranges
			if len(ranges) == 0 {
				return false
			}
			hits := make(map[int]bool)
			for _, hit := range out.lines {
				if hit[0] == i {
					hits[hit[1]] = true
				}
			}
			for _, r := range ranges {
				for n := r[0]; n < r[1]; n++ {
					if !hits[n] {
						return false
					}
				}
			}
		}
		return true
	}
	return false
}

func (run *comparison) verifyCaller(t Target, in Input, before, after Outcome) {
	auto, _ := run.ctx.Value(jsFallbackKey{}).(*jsFallback)
	if (!run.options.Explore && auto == nil) || !plainJS(t.Path) || len(before.lines) == 0 || len(after.lines) == 0 ||
		before.opaque || after.opaque || len(in.Setup)+len(in.PriorArgs) > 0 {
		return
	}
	trace, ok := run.ctx.Value(lineTraceKey{}).(*lineTrace)
	if !ok {
		return
	}
	if trace.checked == nil {
		trace.checked = make(map[string]*CallerEvidence)
	}
	var verified []int
	for i, skip := range run.Skipped {
		if len(trace.checked) >= 12 {
			break
		}
		if skip.Reason != "indirect_exports_only" || !plainJS(skip.Path) {
			continue
		}
		if auto != nil && !auto.callers[t.Path+"\x00"+t.Name][skip.Path] {
			continue
		}
		if _, done := trace.checked[skip.Path]; done || !trace.coveredByPair(skip.Path, before, after) {
			continue
		}
		// Replay the same call once without tracing. Each file still needs
		// complete hits from this input in both revisions.
		if len(verified) == 0 {
			trace.checked[skip.Path] = nil
			check, reason := pair(pairedContext(run.ctx, 1), run.roots, t, []Input{in})
			if reason != "" || check[0][0].opaque || check[1][0].opaque ||
				encode(check[0][0]) != encode(before) || encode(check[1][0]) != encode(after) {
				return
			}
		}
		trace.checked[skip.Path] = &CallerEvidence{Path: t.Path, Function: t.Name}
		verified = append(verified, i)
	}
	for i := len(verified) - 1; i >= 0; i-- {
		run.Skipped = slices.Delete(run.Skipped, verified[i], verified[i]+1)
	}
}
