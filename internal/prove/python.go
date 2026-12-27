package prove

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
)

// Discovery uses only the AST. Importing the module is reserved for execution.
//
//go:embed python.py
var pythonAdapter string

func pythonTargets(ctx context.Context, root, path string, lines []int) ([]Target, error) {
	var functions []struct {
		Name   string  `json:"name"`
		Inputs []Input `json:"inputs"`
	}
	if err := pythonRequest(ctx, root, map[string]any{"path": path, "lines": lines}, &functions); err != nil {
		return nil, err
	}
	var targets []Target
	for _, fn := range functions {
		targets = append(targets, Target{Path: path, Name: fn.Name, Inputs: fn.Inputs})
	}
	return targets, nil
}

func pythonRun(ctx context.Context, root string, t Target, inputs []Input) ([]Outcome, error) {
	var outcomes []Outcome
	if err := pythonRequest(ctx, root, map[string]any{"path": t.Path, "name": t.Name, "inputs": inputs}, &outcomes); err != nil {
		return nil, err
	}
	if len(outcomes) != len(inputs) {
		return nil, fmt.Errorf("python: received %d results for %d inputs", len(outcomes), len(inputs))
	}
	return outcomes, nil
}

func pythonRequest(ctx context.Context, root string, request, result any) error {
	b, err := json.Marshal(request)
	if err != nil {
		return err
	}
	// Keep project modules off sys.path until the runner has loaded its dependencies.
	out, err := runProcess(ctx, root, b, "python3", "-I", "-B", "-c", pythonAdapter)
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
