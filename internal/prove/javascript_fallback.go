package prove

import "context"

// Let discovery try package links when the edited JS module exposes no
// direct target. This is narrower than --explore: no input recombination,
// no tracing of unrelated public calls and at most twelve unresolved files.
type jsFallback struct {
	files   map[string]bool
	callers map[string]map[string]bool
}
type jsFallbackKey struct{}

func (f *jsFallback) discovery(ctx context.Context, path string, explore bool) context.Context {
	if explore || !plainJS(path) || len(f.files) >= 12 {
		return ctx
	}
	return context.WithValue(ctx, jsFallbackKey{}, f)
}

func (f *jsFallback) remember(ctx context.Context, path string, t Target) {
	if ctx.Value(jsFallbackKey{}) != f || !t.Indirect || !plainJS(t.Path) {
		return
	}
	if f.files == nil {
		f.files = map[string]bool{}
		f.callers = map[string]map[string]bool{}
	}
	f.files[path] = true
	key := t.Path + "\x00" + t.Name
	if f.callers[key] == nil {
		f.callers[key] = map[string]bool{}
	}
	f.callers[key][path] = true
}

func (f *jsFallback) trace(ctx context.Context, roots [2]string, r *Report) context.Context {
	if len(f.files) == 0 {
		return ctx
	}
	wanted := map[string]bool{}
	for _, s := range r.Skipped {
		if s.Reason == "indirect_exports_only" && f.files[s.Path] {
			wanted[s.Path] = true
		}
	}
	if len(wanted) == 0 {
		return ctx
	}
	var edits []Edit
	for _, edit := range r.Edits {
		if !plainJS(edit.Path) || wanted[edit.Path] {
			edits = append(edits, edit)
		}
	}
	return context.WithValue(withLineTrace(ctx, roots, edits, true), jsFallbackKey{}, f)
}

func jsCallerTrace(ctx context.Context, root string, t Target) []traceFile {
	files := jsLineTraceRequest(ctx, root)
	f, ok := ctx.Value(jsFallbackKey{}).(*jsFallback)
	if !ok {
		return files
	}
	linked := f.callers[t.Path+"\x00"+t.Name]
	found := false
	for i, file := range files {
		if !linked[file.Path] {
			files[i] = traceFile{}
			continue
		}
		found = true
	}
	if !found {
		return nil
	}
	return files
}
