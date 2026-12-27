package prove

import (
	"context"
	"path/filepath"
	"sort"
)

// LineCoverage lists observed changed lines on either side. A blank list
// can include non-executable edits, code loaded before a call and untested paths.
type LineCoverage struct {
	Path string `json:"path"`
	Base []int  `json:"base"`
	Head []int  `json:"head"`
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
	roots [2]string
	files [2][]traceFile
	seen  [2]map[LineHit]bool
}

func withLineTrace(ctx context.Context, roots [2]string, edits []Edit) context.Context {
	trace := &lineTrace{roots: roots}
	indices := make(map[string]int)
	for _, edit := range edits {
		if filepath.Ext(edit.Path) != ".py" {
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
	if trace, ok := ctx.Value(lineTraceKey{}).(*lineTrace); ok {
		for side, path := range trace.roots {
			if path == root && trace.seen[side] != nil {
				return trace.files[side]
			}
		}
	}
	return nil
}

// Only the comparison loop updates the sets, after a pair is accepted. Do
// not count rejected probes, unsupported outcomes or unconfirmed differences.
func collectLineHits(ctx context.Context, before, after Outcome) (fresh bool) {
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
			ranges := trace.files[side][index].Ranges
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
		result[i] = LineCoverage{Path: file.Path, Base: []int{}, Head: []int{}}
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
