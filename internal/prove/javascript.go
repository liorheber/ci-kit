package prove

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"path/filepath"
)

//go:embed javascript.mjs
var jsMain string

//go:embed javascript_types.mjs
var jsTypes string

var jsAdapter = jsTypes + "\n" + jsMain

type jsDiscovery struct {
	Targets []Target
	Callers []struct {
		Path     string
		Lines    []int
		Boundary string
	}
}

// Discovery imports the module in its own process. Use with trusted or isolated code.
func jsTargets(ctx context.Context, root, path string, lines []int) ([]Target, error) {
	var found jsDiscovery
	if err := jsRequest(ctx, root, map[string]any{"path": path, "lines": lines}, &found); err != nil {
		return nil, err
	}
	for i := range found.Targets {
		found.Targets[i].Path = path
	}
	// Keep untrusted module output from selecting a different language or
	// escaping the snapshot. Do not recurse beyond the first caller.
	for _, c := range found.Callers[:min(4, len(found.Callers))] {
		switch filepath.Ext(c.Path) {
		case ".js", ".cjs", ".mjs", ".ts", ".mts", ".cts":
		default:
			continue
		}
		if !filepath.IsLocal(c.Path) || filepath.ToSlash(filepath.Clean(c.Path)) != c.Path {
			continue
		}
		var caller jsDiscovery
		if err := jsRequest(ctx, root, map[string]any{"path": c.Path, "lines": c.Lines, "boundary": c.Boundary}, &caller); err != nil {
			continue
		}
		for _, t := range caller.Targets {
			t.Path = c.Path
			found.Targets = append(found.Targets, t)
		}
	}
	return found.Targets, nil
}

func jsRun(ctx context.Context, root string, t Target, inputs []Input) ([]Outcome, error) {
	var outcomes []Outcome
	if err := jsRequest(ctx, root, map[string]any{"path": t.Path, "name": t.Name, "inputs": inputs}, &outcomes); err != nil {
		return nil, err
	}
	if len(outcomes) != len(inputs) {
		return nil, fmt.Errorf("node: received %d results for %d inputs", len(outcomes), len(inputs))
	}
	return outcomes, nil
}

func jsRequest(ctx context.Context, root string, request, result any) error {
	payload, err := json.Marshal(request)
	if err != nil {
		return err
	}
	out, err := runProcess(ctx, root, payload, "node", "--no-warnings", "--input-type=module", "--eval", jsAdapter)
	if err != nil {
		return err
	}
	dec := json.NewDecoder(bytes.NewReader(out))
	dec.UseNumber()
	if err := dec.Decode(result); err != nil {
		return fmt.Errorf("node: invalid response: %w", err)
	}
	return nil
}
