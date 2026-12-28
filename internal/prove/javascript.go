package prove

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"path/filepath"
	"runtime"
	"time"
)

//go:embed javascript.mjs
var jsMain string

//go:embed javascript_package.mjs
var jsPackageSource string

//go:embed javascript_inputs.mjs
var jsInputs string

//go:embed javascript_records.mjs
var jsRecords string

//go:embed javascript_discovery.mjs
var jsDiscoverySource string

//go:embed javascript_types.mjs
var jsTypes string

//go:embed pipe.js
var jsPipe string

//go:embed javascript_trace.mjs
var jsTraceSource string

//go:embed javascript_runner.mjs
var jsRunner string

var jsAdapter = jsTypes + "\n" + jsMain + "\n" + jsInputs + "\n" + jsRecords + "\n" + jsTraceSource + "\n" + jsPackageSource + "\n" + jsDiscoverySource + "\n" + jsPipe
var jsWatchdog = "const adapterURL = new URL('data:text/javascript;base64," +
	base64.StdEncoding.EncodeToString([]byte(jsAdapter)) + "');\n" + jsRunner + "\n" + jsPipe

type jsDiscovery struct {
	Targets []Target
	Routes  [][]string
	Callers []struct {
		Path     string
		Lines    []int
		Boundary string
	}
}

// A module initializer can write files before discovery returns. Restore
// both snapshots before inspecting any caller or re-export.
func discoverJSModule(ctx context.Context, root string, request map[string]any, result *jsDiscovery) error {
	err := jsRequest(ctx, root, request, result)
	if _, cleanErr := resetScratch(ctx); cleanErr != nil {
		return cleanErr
	}
	return err
}

// Discovery imports the module in its own process. Use with trusted or isolated code.
func jsTargets(ctx context.Context, root, path string, lines []int) ([]Target, error) {
	var found jsDiscovery
	_, automatic := ctx.Value(jsFallbackKey{}).(*jsFallback)
	explore := automatic
	if plainJS(path) {
		for _, file := range jsLineTraceRequest(ctx, root) {
			if file.Path == path {
				explore = true
				break
			}
		}
	}
	if err := discoverJSModule(ctx, root, map[string]any{"path": path, "lines": lines, "explore": explore}, &found); err != nil {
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
		if err := discoverJSModule(ctx, root, map[string]any{"path": c.Path, "lines": c.Lines, "boundary": c.Boundary}, &caller); err != nil {
			continue
		}
		for _, t := range caller.Targets {
			t.Path = c.Path
			found.Targets = append(found.Targets, t)
		}
	}
	// Public import paths are candidate hints, never proof. A successful
	// comparison must still verify the edited file with tracing enabled.
	if explore && (!automatic || len(found.Targets) == 0) {
	routes:
		for _, route := range found.Routes[:min(len(found.Routes), 3)] {
			if len(route) < 2 || len(route) > 7 || route[len(route)-1] != path {
				continue
			}
			for _, part := range route {
				if !plainJS(part) || !filepath.IsLocal(part) || filepath.ToSlash(filepath.Clean(part)) != part {
					continue routes
				}
			}
			var api jsDiscovery
			if err := discoverJSModule(ctx, root, map[string]any{"path": route[0], "route": route, "lines": lines}, &api); err != nil {
				continue
			}
			for _, t := range api.Targets[:min(len(api.Targets), 4)] {
				t.Path, t.Indirect = route[0], true
				found.Targets = append(found.Targets, t)
			}
		}
	}
	return found.Targets, nil
}

func jsRun(ctx context.Context, root string, t Target, inputs []Input) ([]Outcome, error) {
	// Keep the original per-process budget across restarts. Once a call has
	// timed out, only independent calls can be resumed in a fresh process.
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	sequence := false
	for _, in := range inputs {
		if in.Step != "" || in.Source == "setup" {
			sequence = true
			break
		}
	}
	request := map[string]any{"path": t.Path, "name": t.Name}
	if !sequence && plainJS(t.Path) {
		if trace := jsCallerTrace(ctx, root, t); len(trace) > 0 {
			request["trace"] = trace
		}
	}
	outcomes := make([]Outcome, 0, len(inputs))
	for attempt := 0; len(outcomes) < len(inputs); attempt++ {
		rest := inputs[len(outcomes):]
		var batch []struct {
			Outcome
			Opaque bool      `json:"opaque"`
			Lines  []LineHit `json:"lines"`
		}
		request["inputs"] = rest
		err := jsRequest(ctx, root, request, &batch)
		if err != nil {
			if attempt == 0 || ctx.Err() == nil {
				return nil, err
			}
			break
		}
		if len(batch) > len(rest) || len(batch) < len(rest) && (len(batch) == 0 || batch[len(batch)-1].Kind != "timeout") {
			return nil, fmt.Errorf("node: received %d results for %d inputs", len(batch), len(rest))
		}
		for _, result := range batch {
			result.Outcome.opaque = result.Opaque
			if request["trace"] != nil {
				result.Outcome.lines = result.Lines
			}
			outcomes = append(outcomes, result.Outcome)
		}
		if sequence || attempt == 3 {
			break
		}
	}
	for len(outcomes) < len(inputs) {
		outcomes = append(outcomes, Outcome{Kind: "timeout"})
	}
	return outcomes, nil
}

type jsResolveKey struct{}

func jsRequest(ctx context.Context, root string, request map[string]any, result any) error {
	if enabled, _ := ctx.Value(jsResolveKey{}).(bool); enabled {
		request["resolveJS"] = true
	}
	payload, err := json.Marshal(request)
	if err != nil {
		return err
	}
	// Large adapters can exceed the OS limit for a single argument. Consume just
	// the embedded source bytes, leaving the JSON request on stdin.
	loader := jsAdapter
	if _, run := request["name"]; run {
		loader = jsWatchdog
	}
	if runtime.GOOS == "windows" || len(loader) > 96<<10 {
		payload = append([]byte(loader), payload...)
		loader = fmt.Sprintf(`import fs from 'node:fs';
const code = Buffer.alloc(%d);
for (let i=0; i<code.length;) {
  const n = fs.readSync(0, code, i, code.length-i, null);
  if (!n) throw Error('incomplete adapter');
  i += n;
}
await import('data:text/javascript;base64,' + code.toString('base64'));`, len(loader))
	}
	// A zero seed lets V8 choose a random seed. Set this on the parent
	// process before it creates the worker that imports project modules.
	seed := fmt.Sprintf("--random-seed=%d", pairedSeed(ctx)+1)
	out, err := runProcess(ctx, root, payload, "node", seed, "--no-warnings", "--input-type=module", "--eval", loader)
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
