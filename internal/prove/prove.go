package prove

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/liorheber/ci-kit/internal/gitx"
)

func Run(o Options) (Report, error) {
	start := time.Now()
	r := Report{Command: "prove", Files: []string{}, Changes: []Change{}, Skipped: []Skip{}, Sources: map[string]int{}}
	if o.Sandbox != "" && (!imageID.MatchString(o.Sandbox) || o.Trust || o.NodeModules) {
		return r, errors.New("use --sandbox with a local sha256 image ID, without --trust or --node-modules")
	}
	if !o.Trust && !o.DryRun && o.Sandbox == "" {
		return r, errors.New("prove executes repository code. Use --sandbox with a local Docker image, --trust for reviewed local code, or --dry-run to preview files")
	}
	if o.Timeout <= 0 || o.MaxInputs < 1 || o.MaxInputs > 10000 {
		return r, errors.New("use a positive --timeout and --max-inputs between 1 and 10000")
	}
	ctx, cancel := context.WithTimeout(context.Background(), o.Timeout)
	defer cancel()
	ctx, cleanup := withGoCache(ctx)
	defer cleanup()
	var err error
	if r.Base, err = gitx.ResolveSHA(o.Cwd, o.Base); err != nil {
		return r, err
	}
	if r.Head, err = gitx.ResolveSHA(o.Cwd, o.Head); err != nil {
		return r, err
	}
	if r.Files, err = changed(o.Cwd, r.Base, r.Head); err != nil {
		return r, err
	}
	cases, err := loadCases(o)
	if err != nil {
		return r, err
	}
	description := ""
	if o.Description != "" {
		b, err := readLocal(o.Cwd, o.Description)
		if err != nil {
			return r, err
		}
		description = string(b)
	}
	if o.DryRun {
		r.OK = true
		r.Status = "preview"
		r.DurationMS = time.Since(start).Milliseconds()
		return r, nil
	}
	if len(r.Files) == 0 && len(cases) == 0 {
		r.OK = true
		r.Status = "no_targets"
		r.DurationMS = time.Since(start).Milliseconds()
		return r, nil
	}
	tmp, err := os.MkdirTemp("", "ci-kit-prove-")
	if err != nil {
		return r, err
	}
	defer os.RemoveAll(tmp)
	if o.NodeModules {
		modules, err := filepath.Abs(filepath.Join(o.Cwd, "node_modules"))
		if err != nil {
			return r, err
		}
		if info, err := os.Stat(modules); err != nil || !info.IsDir() {
			return r, errors.New("--node-modules requires an installed node_modules directory")
		}
		if err = os.Symlink(modules, filepath.Join(tmp, "node_modules")); err != nil {
			return r, err
		}
	}
	roots := [2]string{filepath.Join(tmp, "base"), filepath.Join(tmp, "head")}
	for side, sha := range []string{r.Base, r.Head} {
		if err = snapshot(ctx, o.Cwd, sha, roots[side]); err != nil {
			return r, err
		}
	}
	if o.Sandbox != "" {
		var dispose func()
		ctx, dispose, err = sandbox(ctx, roots, o.Sandbox, o.Timeout)
		if err != nil {
			return r, err
		}
		defer dispose()
	}
	var targets []Target
	keys := map[string]int{}
	add := func(t Target) {
		key := t.Path + "\x00" + t.Name
		if i, ok := keys[key]; ok {
			targets[i].Inputs = append(targets[i].Inputs, t.Inputs...)
			return
		}
		keys[key] = len(targets)
		targets = append(targets, t)
	}
	for _, c := range cases {
		add(Target{c.Path, c.Function, []Input{c.Input}})
	}
	if o.Replay == "" && !o.RecordedOnly {
		for _, path := range r.Files {
			if ctx.Err() != nil {
				break
			}
			if err = r.discover(ctx, o.Cwd, roots, path, add); err != nil {
				return r, err
			}
		}
	}
	var captured []Case
	r.Targets = len(targets)
	for _, t := range targets {
		if ctx.Err() != nil {
			break
		}
		if !o.RecordedOnly && o.Replay == "" {
			var extra []Input
			for _, in := range t.Inputs {
				if in.Source != "recorded" && in.Source != "test" {
					continue
				}
				if len(in.PriorArgs) > 0 {
					continue
				}
				extra = append(extra, neighbors(in)...)
				if len(extra) >= 48 {
					break
				}
			}
			t.Inputs = append(t.Inputs, extra...)
		}
		t.Inputs = r.unique(t, o.MaxInputs)
		if len(t.Inputs) == 0 {
			r.skip(t, "no_inputs", 1)
			continue
		}
		// A stateful example requires its own process on each side.
		ordinary := make([]Input, 0, len(t.Inputs))
		for _, input := range t.Inputs {
			if len(input.PriorArgs) == 0 {
				ordinary = append(ordinary, input)
				continue
			}
			if ctx.Err() != nil {
				break
			}
			r.compare(ctx, roots, Target{t.Path, t.Name, []Input{input}}, description, o, &captured)
		}
		if len(ordinary) > 0 && ctx.Err() == nil {
			t.Inputs = ordinary
			r.compare(ctx, roots, t, description, o, &captured)
		}
	}
	sort.SliceStable(r.Changes, func(i, j int) bool { return reviewPriority(r.Changes[i]) < reviewPriority(r.Changes[j]) })
	switch {
	case ctx.Err() != nil:
		r.Status = "timeout"
		r.skip(Target{}, "time_budget", 1)
	case len(r.Changes) > 0:
		r.Status = "changed"
	case r.Compared == 0:
		r.Status = "inconclusive"
	case r.incomplete():
		r.Status = "partial"
	default:
		r.Status = "unchanged"
	}
	if len(captured) > 0 {
		if err = saveCases(o.Cwd, o.SaveInputs, captured); err != nil {
			return r, err
		}
		r.SavedInputs = len(captured)
	}
	r.OK = r.Status == "unchanged"
	r.DurationMS = time.Since(start).Milliseconds()
	return r, nil
}

func (r Report) incomplete() bool {
	for _, s := range r.Skipped {
		switch s.Reason {
		case "base_rejected", "unsupported_generated":
			continue
		}
		return true
	}
	return false
}

func (r *Report) discover(ctx context.Context, cwd string, roots [2]string, path string, add func(Target)) error {
	empty := Target{Path: path}
	a, _ := language(path)
	for _, root := range roots {
		info, err := os.Lstat(filepath.Join(root, path))
		if err != nil || !info.Mode().IsRegular() {
			r.skip(empty, "missing_revision", 1)
			return nil
		}
	}
	lines, err := editedLines(cwd, r.Base, r.Head, path)
	if err != nil {
		return err
	}
	found := false
	for side, root := range roots {
		if len(lines[side]) == 0 {
			continue
		}
		ts, err := a.find(ctx, root, path, lines[side])
		if err != nil {
			r.skip(empty, sideName(side)+"_discovery_failed", 1)
			continue
		}
		for _, t := range ts {
			if side == 1 {
				inputs := []Input{}
				for _, in := range t.Inputs {
					if in.Source != "test" {
						inputs = append(inputs, in)
					}
				}
				t.Inputs = inputs
			}
			found = true
			add(t)
		}
	}
	if !found {
		r.skip(empty, "no_changed_function", 1)
	}
	return nil
}

func (r *Report) unique(t Target, limit int) []Input {
	var inputs []Input
	seen := map[string]bool{}
	for _, in := range t.Inputs {
		if in.Source == "" {
			in.Source = "generated"
		}
		if in.Args == nil {
			in.Args = []any{}
		}
		if (Case{t.Path, t.Name, in}).validate() != nil {
			r.skip(t, "invalid_input", 1)
			continue
		}
		if len(in.Kwargs) == 0 {
			in.Kwargs = nil
		}
		key := encode([]any{in.Args, in.Kwargs, in.PriorArgs})
		if seen[key] {
			continue
		}
		seen[key] = true
		if len(inputs) >= limit {
			r.skip(t, "input_limit", 1)
			continue
		}
		inputs = append(inputs, in)
	}
	return inputs
}

func sideName(i int) string { return [2]string{"base", "head"}[i] }

// Keep revisions parallel, with a distinct process and directory for each.
func pair(ctx context.Context, roots [2]string, t Target, inputs []Input) ([2][]Outcome, string) {
	a, _ := language(t.Path)
	prior := 0
	if len(inputs) == 1 && len(inputs[0].PriorArgs) > 0 {
		last := inputs[0]
		prior = len(last.PriorArgs)
		inputs = make([]Input, 0, prior+1)
		for _, args := range last.PriorArgs {
			inputs = append(inputs, Input{Args: args})
		}
		last.PriorArgs = nil
		inputs = append(inputs, last)
	}
	var results [2][]Outcome
	var errs [2]error
	done := make(chan struct{}, 2)
	for i := range roots {
		go func(i int) { results[i], errs[i] = a.run(ctx, roots[i], t, inputs); done <- struct{}{} }(i)
	}
	<-done
	<-done
	for i, err := range errs {
		if errors.Is(err, context.DeadlineExceeded) {
			return results, sideName(i) + "_timeout"
		}
		if err != nil || len(results[i]) != len(inputs) {
			return results, sideName(i) + "_execution_failed"
		}
		for _, outcome := range results[i][:prior] {
			if outcome.Kind != "return" {
				return results, sideName(i) + "_prior_call_failed"
			}
		}
		results[i] = results[i][prior:]
		normalizeRoots(roots[i], results[i])
	}
	return results, ""
}

func supported(o Outcome) bool { return o.Kind == "return" || o.Kind == "throw" }

func (r *Report) compare(ctx context.Context, roots [2]string, t Target, description string, o Options, captured *[]Case) {
	results, reason := pair(ctx, roots, t, t.Inputs)
	if reason != "" {
		r.skip(t, reason, len(t.Inputs))
		return
	}
	for i, in := range t.Inputs {
		if ctx.Err() != nil {
			return
		}
		before, after := results[0][i], results[1][i]
		if !supported(before) || !supported(after) {
			r.skip(t, "unsupported_"+in.Source, 1)
			continue
		}
		if !o.IncludeRejected && in.Source == "generated" && before.Kind == "throw" {
			r.skip(t, "base_rejected", 1)
			continue
		}
		if encode(before) != encode(after) {
			// Recheck alone in fresh processes. A batch's earlier calls may affect state.
			stable := true
			for n := 0; n < 2; n++ {
				check, reason := pair(ctx, roots, t, []Input{in})
				if reason != "" || encode(check[0][0]) != encode(before) || encode(check[1][0]) != encode(after) {
					stable = false
					break
				}
			}
			if !stable {
				r.skip(t, "unstable_or_unconfirmed", 1)
				continue
			}
			m, evidence := mention(description, t, in, before, after)
			cmd := replay(r.Base, r.Head, t, in)
			if o.Sandbox != "" {
				cmd = strings.Replace(cmd, "--trust", "--sandbox "+o.Sandbox, 1)
			}
			if o.NodeModules {
				cmd += " --node-modules"
			}
			r.Changes = append(r.Changes, Change{t.Path, t.Name, in, before, after, cmd, m, evidence})
		}
		if o.SaveInputs != "" {
			*captured = append(*captured, Case{t.Path, t.Name, in})
		}
		r.Compared++
		r.Sources[in.Source]++
	}
}

func Human(r Report) string {
	var b strings.Builder
	fmt.Fprintf(&b, "prove %s  %s → %s  ·  %d calls compared  ·  %d changes  ·  %d ms\n", r.Status, r.Base[:12], r.Head[:12], r.Compared, len(r.Changes), r.DurationMS)
	if r.SavedInputs > 0 {
		fmt.Fprintf(&b, "  saved %d calls\n", r.SavedInputs)
	}
	if r.Status == "preview" {
		for _, p := range r.Files {
			fmt.Fprintf(&b, "  %q\n", p)
		}
	}
	for _, c := range r.Changes {
		label := "PR description unavailable"
		if c.Mentioned != nil {
			label = "no mention found"
			if *c.Mentioned {
				label = "possible PR mention " + encode(c.Evidence)
			}
		}
		fmt.Fprintf(&b, "\n%q · %q · %s\n  input   %s\n  base    %s\n  head    %s\n  %s\n", c.Path, c.Function, label, encode(c.Input), encode(c.Before), encode(c.After), c.Replay)
	}
	for _, s := range r.Skipped {
		fmt.Fprintf(&b, "  skipped %d · %q %q · %s\n", s.Count, s.Path, s.Function, s.Reason)
	}
	return b.String()
}
