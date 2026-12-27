package prove

import (
	"context"
	"time"
)

// A speculative input can terminate a worker before the adapter can flush
// earlier results. Never retry a required case, recording or stateful sequence.
func canSplit(inputs []Input) bool {
	if len(inputs) < 2 {
		return false
	}
	for _, in := range inputs {
		if (!in.speculative() && in.Source != "test") || in.Step != "" || len(in.PriorArgs)+len(in.Setup) > 0 {
			return false
		}
	}
	return true
}

// Split on both sides at the same position. Each successful partition is
// compared once, in original order. Unresolved partitions stay visible and
// even a transient exit followed by full recovery is not evidence of a pass.
func (run *comparison) recoverBatch(t Target, reason string) ([]Input, [2][]Outcome) {
	ctx, cancel := context.WithTimeout(run.ctx, 3*time.Second)
	defer cancel()
	// Breadth first so a repeatedly failing prefix cannot starve the tail.
	type span struct {
		start, end int
		reason     string
	}
	n := len(t.Inputs)
	queue := []span{{0, n / 2, reason}, {n / 2, n, reason}}
	budget := min(16, 32-run.recoveryPairs)
	// A write can mask even a matching result. Recheck independent inputs
	// individually, including chosen calls. Keep explicit sequences intact.
	if reason == batchWrite {
		// A successful writer can require one process per input. Leave
		// crash recovery available to unrelated functions and languages.
		budget = min(96, 192-run.writePairs)
		queue = nil
		for i := 0; i < min(n, budget); i++ {
			queue = append(queue, span{i, i + 1, reason})
		}
		if n > budget {
			run.skip(t, reason, n-budget)
		}
	}
	var pairs [2][]Outcome
	for i := range pairs {
		pairs[i] = make([]Outcome, n)
	}
	ok := make([]bool, n)
	for len(queue) > 0 {
		b := queue[0]
		queue = queue[1:]
		size := b.end - b.start
		if ctx.Err() != nil || budget == 0 {
			run.skip(t, b.reason, size)
			continue
		}
		budget--
		if reason == batchWrite {
			run.writePairs++
		} else {
			run.recoveryPairs++
		}
		results, why, exited := pairAttempt(ctx, run.roots, t, t.Inputs[b.start:b.end])
		if why == "" {
			for i := range results {
				copy(pairs[i][b.start:b.end], results[i])
			}
			for i := b.start; i < b.end; i++ {
				ok[i] = true
			}
			continue
		}
		if !exited || size < 2 || budget < len(queue)+2 {
			run.skip(t, why, size)
			continue
		}
		half := b.start + size/2
		queue = append(queue, span{b.start, half, why}, span{half, b.end, why})
	}
	calls := make([]Input, 0, n)
	for i, valid := range ok {
		if !valid {
			continue
		}
		for j := range pairs {
			pairs[j][len(calls)] = pairs[j][i]
		}
		calls = append(calls, t.Inputs[i])
	}
	for i := range pairs {
		pairs[i] = pairs[i][:len(calls)]
	}
	if len(calls) == n && reason != batchWrite {
		run.skip(t, "unstable_batch", 1)
	}
	return calls, pairs
}
