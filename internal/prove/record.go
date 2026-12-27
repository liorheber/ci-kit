package prove

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

//go:embed record.py
var pythonRecorder string

//go:embed record.cjs
var recorderSource string

//go:embed record_esm.cjs
var esmRecorder string

//go:embed record_class.cjs
var classRecorder string

var nodeRecorder = esmRecorder + "\n" + classRecorder + "\n" + recorderSource + "\n" + jsPipe

func nodeSource(p string) bool {
	switch filepath.Ext(p) {
	case ".js", ".cjs", ".mjs", ".ts", ".cts", ".mts":
		return true
	}
	return false
}

func validateRecording(o Options) error {
	supplied := 0
	for _, file := range []string{o.Record, o.Inputs, o.Chosen} {
		if file != "" {
			supplied++
		}
	}
	if o.Sequence && (o.Replay != "" || supplied != 1 || strings.HasPrefix(o.Record, "pytest:") || strings.HasPrefix(o.Record, "go:")) {
		return errors.New("--sequence requires one --inputs file, --chosen file or --record script")
	}
	if o.Record == "" {
		return nil
	}
	name, tests := strings.CutPrefix(o.Record, "pytest:")
	name, goTests := strings.CutPrefix(name, "go:")
	if tests && goTests || o.Replay != "" || !filepath.IsLocal(name) || filepath.ToSlash(filepath.Clean(name)) != name || strings.HasPrefix(name, "-") || strings.ContainsAny(name, "\\:\x00\r\n") || (!tests && !goTests && filepath.Ext(name) != ".py" && !nodeSource(name)) {
		return errors.New("--record expects a base-relative Python or Node script, pytest:path or go:directory, without --replay")
	}
	return nil
}

// Never collect calls from the head tests. The workload runs in a third
// checkout so its writes cannot accidentally become comparison fixtures.
func (r *Report) record(ctx context.Context, o Options, root string) ([]Case, error) {
	path, pytest := strings.CutPrefix(o.Record, "pytest:")
	path, goTests := strings.CutPrefix(path, "go:")
	if err := snapshot(ctx, o.Cwd, r.Base, root); err != nil {
		return nil, err
	}
	if goTests {
		calls, skipped, limited, err := recordGo(ctx, o, root, path, r.Files)
		if err != nil {
			return nil, err
		}
		r.recordStats(path, len(calls), skipped, limited)
		return calls, nil
	}
	info, err := os.Stat(filepath.Join(root, path))
	if err != nil || (!pytest && !info.Mode().IsRegular()) {
		return nil, errors.New("--record path unavailable in base commit")
	}
	node := !pytest && nodeSource(path)
	files := []string{}
	for _, p := range r.Files {
		if node && nodeSource(p) || !node && filepath.Ext(p) == ".py" {
			files = append(files, p)
		}
	}
	if len(files) == 0 {
		return nil, errors.New("--record requires changed sources matching the workload language")
	}
	if o.Sandbox != "" {
		var dispose func()
		ctx, dispose, err = startSandboxes(ctx, []string{root}, []string{o.Sandbox}, o.Timeout)
		if err != nil {
			return nil, err
		}
		defer dispose()
	}
	req, _ := json.Marshal(map[string]any{"path": path, "pytest": pytest, "sequence": o.Sequence, "files": files, "limit": min(o.MaxInputs, 1024)})
	var b []byte
	if node {
		b, err = runProcess(ctx, root, req, "node", "--eval", nodeRecorder)
	} else {
		b, err = runProcess(ctx, root, req, "python3", "-I", "-B", "-c", pythonRecorder)
	}
	if err != nil {
		return nil, fmt.Errorf("base recording failed (check script, test dependencies and timeout): %w", err)
	}
	var response struct {
		Calls   []Case
		Skipped int
		Limited bool
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	dec.DisallowUnknownFields()
	if err = dec.Decode(&response); err != nil {
		return nil, errors.New("invalid base recorder output")
	}
	if o.Sequence && (response.Limited || response.Skipped > 0) {
		return nil, errors.New("incomplete recording, use an explicit setup with JSON arguments")
	}
	allowed := map[string]bool{}
	for _, file := range files {
		allowed[file] = true
	}
	for i, c := range response.Calls {
		if !allowed[c.Path] || c.validate() != nil || len(c.PriorArgs) > 0 || len(c.Setup) > 0 {
			return nil, errors.New("invalid recorded call")
		}
		response.Calls[i].Source = "recorded"
	}
	r.recordStats(path, len(response.Calls), response.Skipped, response.Limited)
	return response.Calls, nil
}

func (r *Report) recordStats(path string, count, skipped int, limited bool) {
	t := Target{Path: path}
	if count == 0 {
		r.skip(t, "no_recorded_calls", 1)
	}
	if skipped > 0 {
		r.skip(t, "unrecordable_call", skipped)
	}
	if limited {
		r.skip(t, "recording_limit", 1)
	}
}

// With --sequence each prefix is a standalone witness. Never join a
// truncated trace or infer order across independent test cases.
func sequenceCases(calls []Case) ([]Case, error) {
	if len(calls) < 1 || len(calls) > 33 {
		return nil, errors.New("--sequence requires 1 to 33 calls")
	}
	var prior []SetupCall
	out := make([]Case, 0, len(calls))
	for _, c := range calls {
		if c.Path != calls[0].Path || c.Typed || c.Observe != nil || len(c.Prepare)+len(c.Then)+len(c.Setup)+len(c.PriorArgs) > 0 {
			return nil, errors.New("--sequence expects plain calls from a single file")
		}
		c.Setup = prior
		if err := c.validate(); err != nil {
			return nil, err
		}
		out = append(out, c)
		prior = append(prior, SetupCall{Function: c.Function, Args: c.Args, Kwargs: c.Kwargs, rawKeywords: c.rawKeywords})
	}
	return out, nil
}
