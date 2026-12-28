package prove

import (
	"context"
	"errors"
	"path/filepath"
)

// Keep revisions parallel, with a distinct process and directory for each.
func pair(ctx context.Context, roots [2]string, t Target, inputs []Input) ([2][]Outcome, string) {
	results, reason, _ := pairAttempt(ctx, roots, t, inputs)
	return results, reason
}

func executePair(ctx context.Context, roots [2]string, t Target, inputs []Input) ([2][]Outcome, string, bool) {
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
	bound := [2]Target{t, t}
	if filepath.Ext(t.Path) == ".go" {
		var reason string
		bound, reason = goPairTargets(ctx, roots, t, inputs)
		if reason != "" {
			return results, reason, false
		}
	}
	var errs [2]error
	done := make(chan struct{}, 2)
	for i := range roots {
		go func(i int) { results[i], errs[i] = a.run(ctx, roots[i], bound[i], inputs); done <- struct{}{} }(i)
	}
	<-done
	<-done
	for i, err := range errs {
		if err != nil || len(results[i]) != len(inputs) {
			return results, failureReason(i, err, "execution_failed"), errors.Is(err, errProbeExit)
		}
		for _, outcome := range results[i][:prior] {
			results[i][prior].opaque = results[i][prior].opaque || outcome.opaque
			results[i][prior].lines = append(results[i][prior].lines, outcome.lines...)
			if outcome.Kind != "return" {
				return results, sideName(i) + "_prior_call_failed", false
			}
		}
		results[i] = results[i][prior:]
		normalizeRoots(roots[i], results[i])
	}
	return results, "", false
}
