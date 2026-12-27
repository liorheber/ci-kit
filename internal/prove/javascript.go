package prove

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
)

//go:embed javascript.mjs
var jsAdapter string

// Discovery imports the module in its own process. Only use with trusted code.
func jsTargets(ctx context.Context, root, path string, lines []int) ([]Target, error) {
	var targets []Target
	if err := jsRequest(ctx, root, map[string]any{"path": path, "lines": lines}, &targets); err != nil {
		return nil, err
	}
	for i := range targets {
		targets[i].Path = path
	}
	return targets, nil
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
