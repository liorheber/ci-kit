package prove

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"path/filepath"
)

// Discovery uses only the AST. Importing the module is reserved for execution.
//
//go:embed python.py
var pythonSource string

//go:embed branches.py
var branchSource string

//go:embed typed.py
var typedSource string

//go:embed pytrace.py
var traceSource string

//go:embed fluent.py
var fluentSource string

//go:embed patterns.py
var patternSource string

//go:embed instance_examples.py
var sequenceSource string

var pythonAdapter = sequenceSource + "\n" + patternSource + "\n" + fluentSource + "\n" + typedSource + "\n" + traceSource + "\n" + branchSource + "\n" + pythonSource

type skipPythonTestsKey struct{}

func pythonTargets(ctx context.Context, root, path string, lines []int) ([]Target, error) {
	var functions []struct {
		Path   string  `json:"path"`
		Name   string  `json:"name"`
		Inputs []Input `json:"inputs"`
	}
	skipTests, _ := ctx.Value(skipPythonTestsKey{}).(bool)
	request := map[string]any{"path": path, "lines": lines, "skip_tests": skipTests}
	if err := pythonRequest(ctx, root, request, &functions); err != nil {
		return nil, err
	}
	var targets []Target
	for _, fn := range functions {
		// A changed helper or module constant can affect another module.
		if filepath.Ext(fn.Path) != ".py" || !filepath.IsLocal(fn.Path) || filepath.ToSlash(filepath.Clean(fn.Path)) != fn.Path {
			return nil, fmt.Errorf("python: invalid discovered caller path")
		}
		targets = append(targets, Target{Path: fn.Path, Name: fn.Name, Inputs: fn.Inputs})
	}
	return targets, nil
}

// Python's global PRNG starts in the same state on both sides. Vary
// the paired seed between confirmation processes so a difference must
// survive more than a single sequence of draws.
type pythonSeedKey struct{}

func pairedContext(ctx context.Context, seed int) context.Context {
	return context.WithValue(withoutLineTrace(ctx), pythonSeedKey{}, seed)
}

func pythonRun(ctx context.Context, root string, t Target, inputs []Input) ([]Outcome, error) {
	seed, _ := ctx.Value(pythonSeedKey{}).(int)
	request := map[string]any{"path": t.Path, "name": t.Name, "inputs": inputs, "seed": seed}
	if trace := lineTraceRequest(ctx, root); len(trace) > 0 {
		request["trace"] = trace
	}
	var wire []struct {
		Outcome
		Opaque bool      `json:"opaque"`
		Lines  []LineHit `json:"lines"`
	}
	if err := pythonRequest(ctx, root, request, &wire); err != nil {
		return nil, err
	}
	if len(wire) != len(inputs) {
		return nil, fmt.Errorf("python: received %d results for %d inputs", len(wire), len(inputs))
	}
	outcomes := make([]Outcome, len(inputs))
	for i, result := range wire {
		outcomes[i] = result.Outcome
		outcomes[i].lines = result.Lines
		outcomes[i].opaque = result.Opaque
	}
	return outcomes, nil
}

func pythonRequest(ctx context.Context, root string, request, result any) error {
	b, err := json.Marshal(request)
	if err != nil {
		return err
	}
	// Keep project modules off sys.path until the runner has loaded its dependencies.
	// Keep the embedded adapter off the command line (in particular on
	// Windows). Only the fixed-length embedded prefix is executable.
	loader := fmt.Sprintf("import sys; exec(compile(sys.stdin.buffer.read(%d), '<prove>', 'exec'))", len(pythonAdapter))
	out, err := runProcess(ctx, root, append([]byte(pythonAdapter), b...), "python3", "-I", "-B", "-c", loader)
	if err != nil {
		return err
	}
	// Preserve large integers and the difference between int and float on replay.
	dec := json.NewDecoder(bytes.NewReader(out))
	dec.UseNumber()
	if err := dec.Decode(result); err != nil {
		return fmt.Errorf("python: invalid response: %w", err)
	}
	return nil
}
