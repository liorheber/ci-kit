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
	r := Report{Command: "prove", Coverage: []Coverage{}, Files: []string{}, Changes: []Change{}, Skipped: []Skip{}, Sources: map[string]int{}}
	if (o.Explore || o.Minimize) && (o.RecordedOnly || o.DryRun || o.Replay != "" || o.Sequence) {
		return r, errors.New("--explore and --minimize cannot be used with --recorded-only, --dry-run, --replay or --sequence")
	}
	if o.SaveContract != "" && (o.DryRun || o.SaveInputs != "") {
		return r, errors.New("--save-contract cannot be combined with --dry-run or --save-inputs")
	}
	if err := o.validateDecision(); err != nil {
		return r, err
	}
	if err := configureChooser(&o); err != nil {
		return r, err
	}
	if err := validatePrefix(o.GoImport); err != nil {
		return r, err
	}
	if o.Sandbox != "" && (!imageID.MatchString(o.Sandbox) || o.Trust || o.NodeModules) {
		return r, errors.New("use --sandbox with a local sha256 image ID, without --trust or --node-modules")
	}
	if o.HeadSandbox != "" && (o.Sandbox == "" || !imageID.MatchString(o.HeadSandbox)) {
		return r, errors.New("--head-sandbox requires --sandbox and a local sha256 image ID")
	}
	r.BaseImage, r.HeadImage = o.Sandbox, o.Sandbox
	if o.HeadSandbox != "" {
		r.HeadImage = o.HeadSandbox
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
	if err := validateRecording(o); err != nil {
		return r, err
	}
	required, err := r.loadGate(o)
	if err != nil {
		return r, err
	}
	cases, err := loadCases(o)
	if err != nil {
		return r, err
	}
	if len(required) > 0 {
		all := make([]Case, 0, len(required)+len(cases))
		for _, req := range required {
			all = append(all, req.Case)
		}
		cases = append(all, cases...)
	}
	if o.Proposals != "" {
		for _, c := range cases {
			if c.Source == "proposed" {
				r.ProposalsLoaded++
			}
		}
	}
	if o.Sequence {
		o.RecordedOnly = true
		if o.Inputs != "" || o.Chosen != "" {
			cases, err = sequenceCases(cases)
			if err != nil {
				return r, err
			}
		}
	}
	description := ""
	if o.Description != "" {
		b, err := readLocal(o.Cwd, o.Description)
		if err != nil {
			return r, err
		}
		description = string(b)
	}
	byPath := map[string][]Edit{}
	for _, path := range r.Files {
		if !o.DryRun && (o.RecordedOnly || o.Replay != "") && !strings.HasSuffix(path, ".py") {
			continue
		}
		if ctx.Err() != nil {
			return r, ctx.Err()
		}
		edits, err := fileEdits(o.Cwd, r.Base, r.Head, path)
		if err != nil {
			return r, err
		}
		if len(r.Edits)+len(edits) > 50000 {
			return r, errors.New("too many edit hunks")
		}
		r.Edits = append(r.Edits, edits...)
		byPath[path] = edits
	}
	if o.DryRun {
		r.BaseProject = discoverProject(ctx, o.Cwd, r.Base, r.Files)
		r.HeadProject = discoverProject(ctx, o.Cwd, r.Head, r.Files)
		r.InputChecks, err = previewCalls(ctx, o.Cwd, r.Base, r.Head, cases)
		if err != nil {
			return r, err
		}
		r.OK = true
		r.Status = "preview"
		r.DurationMS = time.Since(start).Milliseconds()
		return r, nil
	}
	if len(r.Files) == 0 && len(cases) == 0 && o.Record == "" {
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
	ctx, dirs, err := workspaceRoots(ctx, tmp, o.GoImport)
	if err != nil {
		return r, err
	}
	if o.ResolveJS {
		ctx = context.WithValue(ctx, jsResolveKey{}, true)
	}
	roots := [2]string{dirs[0], dirs[1]}
	ctx, cleanupJava := withJavaCache(ctx, roots[0])
	defer cleanupJava()
	for side, sha := range []string{r.Base, r.Head} {
		if err = snapshot(ctx, o.Cwd, sha, roots[side]); err != nil {
			return r, err
		}
	}
	// Capture source before any workload could modify the snapshots.
	var plan *aiPlan
	if o.AI {
		plan = prepareAI(aiExcerpts(ctx, roots, r.Edits))
	}
	if o.Record != "" {
		recorded, err := r.record(ctx, o, dirs[2])
		if err != nil {
			return r, err
		}
		if o.Sequence {
			recorded, err = sequenceCases(recorded)
			if err != nil {
				return r, err
			}
		}
		cases = append(cases, recorded...)
	}
	if o.Sandbox != "" {
		var dispose func()
		ctx, dispose, err = startSandboxes(ctx, roots[:], []string{r.BaseImage, r.HeadImage}, o.Timeout)
		if err != nil {
			return r, err
		}
		defer dispose()
	}
	ctx = withLineTrace(ctx, roots, r.Edits, o.Explore)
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
		add(Target{Path: c.Path, Name: c.Function, Inputs: []Input{c.Input}})
	}
	if o.Replay == "" && !o.RecordedOnly {
		for _, path := range r.Files {
			if ctx.Err() != nil {
				break
			}
			if err = r.discover(ctx, byPath[path], roots, path, func(t Target) {
				add(t)
				if plan != nil {
					plan.register(t, keys[t.Path+"\x00"+t.Name])
				}
			}); err != nil {
				return r, err
			}
		}
	}
	run := comparison{frontiers: map[*Coverage]*frontier{}, Report: &r, ctx: ctx, roots: roots, options: o, description: description}
	r.Targets = len(targets)
	for _, t := range targets {
		r.Coverage = append(r.Coverage, Coverage{Path: t.Path, Function: t.Name})
	}
	run.checkRequired(required, keys)
	var queues [][]candidate
	var emptyTargets []int
	for i, t := range targets {
		coverage := &r.Coverage[i]
		if ctx.Err() != nil {
			break
		}
		// A generic neighbor can violate a TypeScript interface. Use the
		// language adapter's typed generator and keep explicit calls as given.
		ext := filepath.Ext(t.Path)
		if !o.RecordedOnly && o.Replay == "" && ext != ".java" && ext != ".ts" && ext != ".mts" && ext != ".cts" {
			var extra []Input
			for _, in := range t.Inputs {
				if in.Source != "recorded" && in.Source != "chosen" && in.Source != "test" {
					continue
				}
				if in.Typed || in.Observe != nil || len(in.Prepare)+len(in.Then)+len(in.PriorArgs)+len(in.Setup) > 0 {
					continue
				}
				extra = append(extra, neighbors(in)...)
				if len(extra) >= 48 {
					break
				}
			}
			t.Inputs = append(t.Inputs, extra...)
		}
		if o.Proposals != "" {
			// Never let a duplicate proposal hide an error observed by a
			// real base caller or displace a reviewed input at the cap.
			order := func(in Input) int {
				switch in.Source {
				case "proposed":
					return 1
				case "generated":
					return 2
				default:
					return 0
				}
			}
			sort.SliceStable(t.Inputs, func(i, j int) bool { return order(t.Inputs[i]) < order(t.Inputs[j]) })
		}
		t.Inputs = r.unique(t, o.MaxInputs)
		coverage.Inputs = len(t.Inputs)
		if plan != nil {
			plan.remember(i, t.Inputs)
		}
		if len(t.Inputs) == 0 {
			emptyTargets = append(emptyTargets, i)
			continue
		}
		// A stateful example requires its own process on each side.
		ordinary := make([]Input, 0, len(t.Inputs))
		for _, input := range t.Inputs {
			if input.Source == "contract" {
				continue
			}
			if len(input.PriorArgs)+len(input.Setup) == 0 {
				ordinary = append(ordinary, input)
				continue
			}
			if ctx.Err() != nil {
				break
			}
			run.batch(Target{Path: t.Path, Name: t.Name, Inputs: []Input{input}}, coverage)
		}
		if len(ordinary) > 0 && ctx.Err() == nil {
			// Run reviewed calls first in their own process when mixing
			// them with suggestions. A speculative call can exit the runtime
			// before the adapter writes any earlier observations.
			var groups [][]Input
			if o.Proposals != "" {
				var reviewed, rest []Input
				for _, in := range ordinary {
					if in.Source == "recorded" || in.Source == "chosen" {
						reviewed = append(reviewed, in)
					} else {
						rest = append(rest, in)
					}
				}
				groups = append(groups, reviewed)
				ordinary = rest
			}
			// A generated JS input may hang and force a worker restart.
			if ext != ".py" && ext != ".go" && ext != ".java" {
				var explicit, generated []Input
				for _, input := range ordinary {
					if input.Source == "generated" {
						generated = append(generated, input)
					} else {
						explicit = append(explicit, input)
					}
				}
				groups = append(groups, explicit, generated)
			} else {
				groups = append(groups, ordinary)
			}
			for _, batch := range groups {
				if len(batch) == 0 || ctx.Err() != nil {
					continue
				}
				t.Inputs = batch
				if rest := run.batch(t, coverage); len(rest) > 0 {
					queues = append(queues, rest)
				}
			}
		}
	}
	// Rotate pending confirmations. One function with many changed inputs
	// should not consume the budget before other functions get a turn.
	for len(queues) > 0 && ctx.Err() == nil {
		next := queues[:0]
		for _, q := range queues {
			if ctx.Err() != nil {
				break
			}
			run.confirm(q[0])
			if len(q) > 1 {
				next = append(next, q[1:])
			}
		}
		queues = next
	}
	if plan != nil && o.LLM != "off" {
		run.assist(plan)
	}
	if o.Explore {
		run.explore()
		run.traceGoCallers()
	}
	for _, i := range emptyTargets {
		if r.Coverage[i].Inputs == 0 {
			r.skip(targets[i], "no_inputs", 1)
		}
	}
	for _, coverage := range r.Coverage {
		if coverage.Compared > 0 {
			r.Exercised++
		}
	}
	r.LineCoverage = lineCoverage(ctx)
	sort.SliceStable(r.Changes, func(i, j int) bool { return reviewPriority(r.Changes[i]) < reviewPriority(r.Changes[j]) })
	if plan != nil {
		run.prioritize(plan, nil)
	}
	if o.Minimize {
		run.minimize()
	}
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
	if captured := run.captured; len(captured) > 0 {
		if err = saveCases(o.Cwd, o.SaveInputs, captured); err != nil {
			return r, err
		}
		r.SavedInputs = len(captured)
	}
	if o.SaveContract != "" && len(r.Changes) > 0 {
		if err := saveContract(o.Cwd, o.SaveContract, r.Changes); err != nil {
			return r, err
		}
		r.SavedContract = len(r.Changes)
	}
	r.Gate.finish(&r)
	r.OK = r.Status == "unchanged"
	r.DurationMS = time.Since(start).Milliseconds()
	return r, nil
}

func (r Report) incomplete() bool {
	if r.Exercised < r.Targets {
		return true
	}
	for _, s := range r.Skipped {
		switch s.Reason {
		case "base_rejected", "unsupported_generated":
			continue
		}
		return true
	}
	return false
}

func (r *Report) discover(ctx context.Context, edits []Edit, roots [2]string, path string, add func(Target)) error {
	empty := Target{Path: path}
	a, _ := language(path)
	for _, root := range roots {
		info, err := os.Lstat(filepath.Join(root, path))
		if err != nil || !info.Mode().IsRegular() {
			r.skip(empty, "missing_revision", 1)
			return nil
		}
	}
	lines, anchors, err := editedLines(edits)
	if err != nil {
		return err
	}
	found, direct := false, false
	type key struct{ path, name string }
	adjacent := map[key][]Input{}
	if len(anchors) > 0 {
		ts, err := a.find(ctx, roots[0], path, anchors)
		if err != nil {
			r.skip(empty, "base_examples_failed", 1)
		}
		for _, t := range ts {
			for _, in := range t.Inputs {
				if in.Source == "test" {
					k := key{t.Path, t.Name}
					adjacent[k] = append(adjacent[k], in)
				}
			}
		}
	}
	for side, root := range roots {
		if len(lines[side]) == 0 {
			continue
		}
		discovery := ctx
		if side == 1 && filepath.Ext(path) == ".py" {
			// A test can also introduce an explicit constructor target.
			// Only the base may contribute those targets and examples.
			discovery = context.WithValue(ctx, skipPythonTestsKey{}, true)
		}
		ts, err := a.find(discovery, root, path, lines[side])
		if err != nil {
			r.skip(empty, failureReason(side, err, "discovery_failed"), 1)
			continue
		}
		for _, t := range ts {
			if side == 1 {
				inputs := adjacent[key{t.Path, t.Name}]
				for _, in := range t.Inputs {
					if in.Source != "test" {
						inputs = append(inputs, in)
					}
				}
				t.Inputs = inputs
			}
			found = true
			direct = direct || !t.Indirect
			add(t)
		}
	}
	if !found {
		r.skip(empty, "no_changed_function", 1)
	} else if !direct {
		r.skip(empty, "indirect_exports_only", 1)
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
		key := inputKey(in)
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
	if len(inputs) == 1 && len(inputs[0].PriorArgs)+len(inputs[0].Setup) > 0 {
		last := inputs[0]
		prior = len(last.PriorArgs) + len(last.Setup)
		inputs = make([]Input, 0, prior+1)
		for _, args := range last.PriorArgs {
			inputs = append(inputs, Input{Args: args, Source: "setup", Typed: last.Typed})
		}
		for _, step := range last.Setup {
			inputs = append(inputs, Input{Source: "setup", Typed: last.Typed, Step: step.Function, Args: step.Args, Kwargs: step.Kwargs, rawKeywords: step.rawKeywords})
		}
		last.Setup = nil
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
		if err != nil || len(results[i]) != len(inputs) {
			return results, failureReason(i, err, "execution_failed")
		}
		for _, outcome := range results[i][:prior] {
			results[i][prior].opaque = results[i][prior].opaque || outcome.opaque
			results[i][prior].lines = append(results[i][prior].lines, outcome.lines...)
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

type comparison struct {
	responding *aiPlan
	goExamples map[*Coverage][]candidate
	frontiers  map[*Coverage]*frontier
	*Report
	ctx         context.Context
	roots       [2]string
	options     Options
	description string
	captured    []Case
}

type candidate struct {
	coverage      *Coverage
	input         Input
	before, after Outcome
}

func (run *comparison) count(c *Coverage, in Input) {
	if run.options.SaveInputs != "" {
		run.captured = append(run.captured, Case{c.Path, c.Function, in})
	}
	run.Compared++
	c.Compared++
	if in.Source == "ai" {
		c.AICompared++
	}
	run.Sources[in.Source]++
}

// Confirm one witness immediately. Return remaining differences to the
// round-robin queue. No candidate is counted until it reproduces twice.
func (run *comparison) batch(t Target, c *Coverage) []candidate {
	run.track(c, t.Inputs)
	results, reason := pair(run.ctx, run.roots, t, t.Inputs)
	if reason != "" {
		run.skip(t, reason, len(t.Inputs))
		return nil
	}
	var pending []candidate
	for i, in := range t.Inputs {
		if run.ctx.Err() != nil {
			break
		}
		before, after := results[0][i], results[1][i]
		if before.Kind == "timeout" || after.Kind == "timeout" {
			run.skip(t, "js_timeout", 1)
			continue
		}
		if before.opaque || after.opaque {
			run.skip(t, "opaque_argument_state", 1)
		}
		if before.Kind == "invalid_fixture" || after.Kind == "invalid_fixture" {
			run.skip(t, "invalid_fixture", 1)
			continue
		}
		missing := !in.speculative() && ((before.Kind == "missing" && after.Kind == "return") || (after.Kind == "missing" && before.Kind == "return"))
		if !missing && (!supported(before) || !supported(after)) {
			reason := "unsupported_" + in.Source
			if before.Kind == "unsupported" && after.Kind == "unsupported" {
				if stage, ok := before.Value.(string); ok && stage == after.Value {
					switch stage {
					case "go_receiver", "go_argument", "go_snapshot", "go_result":
						if !in.speculative() {
							reason = stage + "_" + in.Source
						}
					case "go_stream_pending", "go_stream_limit", "go_stream_timeout", "go_stream_unsupported":
						// An incomplete stream cannot establish equality even if
						// other inputs to this function returned closed channels.
						reason = stage + "_" + in.Source
					}
				}
			}
			if supported(before) != supported(after) {
				reason = "asymmetric_unsupported"
			}
			run.skip(t, reason, 1)
			continue
		}
		if !run.options.IncludeRejected && in.speculative() && before.Kind == "throw" {
			run.feedback(t, in, "base_rejected", before, after)
			run.skip(t, "base_rejected", 1)
			continue
		}
		if encode(before) == encode(after) {
			fresh := collectLineHits(run.ctx, before, after, plainJS(t.Path))
			run.feedback(t, in, "same", before, after)
			if before.Kind == "return" {
				run.frontiers[c].observe(in, fresh)
				run.verifyCaller(t, in, before, after)
				run.keepGoExample(c, in, before, after)
			}
			run.count(c, in)
			continue
		}
		pending = append(pending, candidate{c, in, before, after})
	}
	if len(pending) == 0 {
		return nil
	}
	run.confirm(pending[0])
	return pending[1:]
}

// Start each language runtime with the same seed on both sides. Use
// independent streams across confirmations to catch sampling noise.
type pairedSeedKey struct{}

func pairedContext(ctx context.Context, seed int) context.Context {
	return context.WithValue(withoutLineTrace(ctx), pairedSeedKey{}, seed)
}

func pairedSeed(ctx context.Context) int {
	seed, _ := ctx.Value(pairedSeedKey{}).(int)
	return seed
}

func (run *comparison) confirm(x candidate) {
	t := Target{Path: x.coverage.Path, Name: x.coverage.Function}
	if !run.repeatable(t, x) {
		run.skip(t, "unstable_or_unconfirmed", 1)
		return
	}
	run.addChange(t, x)
}

func (run *comparison) repeatable(t Target, x candidate) bool {
	in := x.input
	for n := 0; n < 2; n++ {
		check, reason := pair(pairedContext(run.ctx, n+1), run.roots, t, []Input{in})
		if reason != "" || encode(check[0][0]) != encode(x.before) || encode(check[1][0]) != encode(x.after) ||
			(in.Source == "contract" && (check[0][0].opaque || check[1][0].opaque)) {
			return false
		}
	}
	return true
}

func (run *comparison) addChange(t Target, x candidate) {
	c, in := x.coverage, x.input
	collectLineHits(run.ctx, x.before, x.after, plainJS(t.Path))
	run.feedback(t, in, "changed", x.before, x.after)
	m, evidence := mention(run.description, t, in, x.before, x.after)
	cmd := run.replayCommand(t, in)
	run.Changes = append(run.Changes, Change{t.Path, t.Name, in, x.before, x.after, cmd, m, evidence})
	run.keepGoExample(c, in, x.before, x.after)
	c.Changes++
	run.count(c, in)
}

func (run *comparison) replayCommand(t Target, in Input) string {
	cmd := replay(run.Base, run.Head, t, in)
	if run.options.Sandbox != "" {
		cmd = strings.Replace(cmd, "--trust", "--sandbox "+run.options.Sandbox, 1)
	}
	if run.options.HeadSandbox != "" {
		cmd = strings.Replace(cmd, " --replay ", " --head-sandbox "+run.options.HeadSandbox+" --replay ", 1)
	}
	if run.options.NodeModules {
		cmd += " --node-modules"
	}
	if run.options.GoImport != "" {
		cmd += " --go-import " + run.options.GoImport
	}
	if run.options.ResolveJS {
		cmd += " --resolve-js"
	}
	return cmd
}

func Human(r Report) string {
	var b strings.Builder
	fmt.Fprintf(&b, "prove %s  %s → %s  ·  %d calls compared  ·  %d changes  ·  %d ms\n", r.Status, r.Base[:12], r.Head[:12], r.Compared, len(r.Changes), r.DurationMS)
	if r.SavedContract > 0 {
		fmt.Fprintf(&b, "  saved %d calls with base expectations for review\n", r.SavedContract)
	}
	if g := r.Gate; g != nil {
		fmt.Fprintf(&b, "  gate %s · %q from base · %d/%d verified · %s\n", g.Status, g.Path, g.Verified, g.Required, g.Scope)
		for _, check := range g.Cases {
			if check.Status == "incomplete" || check.Status == "changed" {
				fmt.Fprintf(&b, "  line %d · %q · %q · %s %s\n", check.Line, check.Path, check.Function, check.Status, check.Reason)
				if check.Expected != nil {
					fmt.Fprintf(&b, "    expected %s · base %s\n", check.Expected, encode(check.Actual))
				}
				if check.Replay != "" {
					fmt.Fprintf(&b, "    %s\n", check.Replay)
				}
			}
		}
	}
	if r.BaseImage != "" && r.HeadImage != r.BaseImage {
		fmt.Fprintf(&b, "  different runtime images · base %s · head %s\n", r.BaseImage, r.HeadImage)
	}
	if r.Targets > 0 {
		fmt.Fprintf(&b, "  %d/%d targets exercised\n", r.Exercised, r.Targets)
		for _, c := range r.Coverage {
			if c.Compared == 0 {
				fmt.Fprintf(&b, "  untested %q · %q\n", c.Path, c.Function)
			}
		}
	}
	for _, c := range r.Coverage {
		if via := c.EnteredVia; via != nil {
			fmt.Fprintf(&b, "  %q · %q entered through %q · %q on both revisions (no direct comparison)\n", c.Path, c.Function, via.Path, via.Function)
		}
	}
	for _, hit := range r.LineCoverage {
		language := "Python"
		if plainJS(hit.Path) {
			language = "JavaScript"
		}
		fmt.Fprintf(&b, "  %q · edited %s lines observed on base %v · head %v\n", hit.Path, language, hit.Base, hit.Head)
		if via := hit.VerifiedCaller; via != nil {
			fmt.Fprintf(&b, "    verified through %q · %q\n", via.Path, via.Function)
		}
	}
	if a := r.AI; a != nil {
		fmt.Fprintf(&b, "  AI inputs · %s / %s · %s · %d rounds · %d calls compared\n", a.Provider, a.Model, a.Status, len(a.Rounds), r.Sources["ai"])
	}
	if e := r.Exploration; e != nil {
		fmt.Fprintf(&b, "  exploration · %d of %d calls compared · %d changes\n", e.Compared, e.Attempts, e.Changes)
	}
	if d := r.Decisions; d != nil {
		fmt.Fprintf(&b, "  advisory review · %s · %s\n", d.Provider, d.Status)
		for _, a := range d.Reviews {
			c := r.Changes[a.ChangeIndex]
			fmt.Fprintf(&b, "  review %.2f · %q · %q · %s\n", a.ReviewScore, c.Path, c.Function, effect(c))
		}
	}
	if r.SavedInputs > 0 {
		fmt.Fprintf(&b, "  saved %d calls\n", r.SavedInputs)
	}
	if r.Status == "preview" {
		if plan := r.BaseProject; plan != nil {
			for _, w := range plan.Workloads {
				fmt.Fprintf(&b, "  base workload to review · --record %q\n", w)
			}
		}
		for _, check := range r.InputChecks {
			fmt.Fprintf(&b, "  %q · %q · %d calls · base %s · head %s\n", check.Path, check.Function, check.Calls, check.Base, check.Head)
		}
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
		if smallNumericChange(c) {
			label += " · small numeric difference"
		}
		fmt.Fprintf(&b, "\n%q · %q · %s\n  input   %s\n  base    %s\n  head    %s\n  %s\n", c.Path, c.Function, label, encode(c.Input), encode(c.Before), encode(c.After), c.Replay)
	}
	for _, short := range r.Reductions {
		fmt.Fprintf(&b, "  shorter input for changes[%d]  %s\n  %s\n", short.ChangeIndex, encode(short.Input), short.Replay)
	}
	for _, s := range r.Skipped {
		fmt.Fprintf(&b, "  skipped %d · %q %q · %s\n", s.Count, s.Path, s.Function, s.Reason)
	}
	return b.String()
}
