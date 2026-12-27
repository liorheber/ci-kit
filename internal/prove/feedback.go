package prove

import (
	"encoding/json"
	"maps"
	"path/filepath"
	"sort"
	"time"
)

// Keep a few plain, successful examples per target. Prefer examples that
// reached a new edited line. Cross their arguments with other valid calls
// before trying local neighbors. Never use a guest value as executable input.
type frontier struct {
	seen         map[string]bool
	seeds, novel []Input
	started      bool
}

type Exploration struct {
	Attempts int `json:"attempts"`
	Compared int `json:"compared"`
	Changes  int `json:"changes"`
}

func (run *comparison) track(c *Coverage, inputs []Input) {
	if !run.options.Explore {
		return
	}
	f := run.frontiers[c]
	if f == nil {
		python := filepath.Ext(c.Path) == ".py"
		eligible := false
		for _, in := range inputs {
			if in.plainSeed() && (python || (len(in.Args) >= 2 && len(in.Kwargs) == 0)) {
				eligible = true
				break
			}
		}
		if !eligible {
			return
		}
		if len(run.frontiers) >= 32 {
			return
		}
		f = &frontier{seen: map[string]bool{}}
		run.frontiers[c] = f
	}
	for _, in := range inputs {
		f.seen[inputKey(in)] = true
	}
}

func (in Input) plainSeed() bool {
	return !in.Typed && in.Step == "" && len(in.Receiver) == 0 && in.Observe == nil &&
		len(in.Setup)+len(in.PriorArgs)+len(in.Prepare)+len(in.Then) == 0 &&
		len(in.Args)+len(in.Kwargs) <= 8 && len(encode(in)) <= 4096
}

func (f *frontier) observe(in Input, fresh bool) {
	if f == nil || !in.plainSeed() {
		return
	}
	if fresh && len(f.novel) < 8 {
		f.novel = append(f.novel, in)
	}
	if len(f.seeds) < 16 {
		f.seeds = append(f.seeds, in)
	}
}

func (f *frontier) next(c *Coverage, limit int) []Input {
	if limit <= 0 || (len(f.novel) == 0 && f.started) {
		return nil
	}
	var calls []Input
	emit := func(in Input) bool {
		in.Source = "generated"
		key := inputKey(in)
		if len(key) <= 4096 && !f.seen[key] && (Case{c.Path, c.Function, in}).validate() == nil {
			f.seen[key] = true
			calls = append(calls, in)
		}
		return len(calls) >= limit
	}
	fresh := f.novel
	f.novel = nil
	// An edit behind a compound guard may have no line hits yet. Allow
	// one round with accepted examples before requiring new coverage.
	if !f.started && len(fresh) == 0 {
		fresh = f.seeds[:min(len(f.seeds), 4)]
	}
	f.started = true
	// Outside Python we have no line feedback. Only recombine values the
	// adapter has already accepted at that position. Do not perturb literal
	// types, constructor arguments or the Go fixture protocol.
	python := filepath.Ext(c.Path) == ".py"
	for _, seed := range fresh {
		if !python && (len(seed.Args) < 2 || len(seed.Kwargs) != 0) {
			continue
		}
		for _, other := range f.seeds {
			if len(other.Args) != len(seed.Args) || (!python && len(other.Kwargs) != 0) {
				continue
			}
			if len(seed.Kwargs) > 0 && len(other.Kwargs) > 0 {
				var keys []string
				for k := range other.Kwargs {
					if _, present := seed.Kwargs[k]; present {
						keys = append(keys, k)
					}
				}
				sort.Strings(keys)
				var raw map[string]json.RawMessage
				if len(other.rawKeywords) > 0 {
					if err := json.Unmarshal(other.rawKeywords, &raw); err != nil {
						continue
					}
				}
				for _, k := range keys {
					x := seed
					x.Kwargs = maps.Clone(seed.Kwargs)
					x.Kwargs[k] = other.Kwargs[k]
					value := raw[k]
					if value == nil {
						value = json.RawMessage(encode(x.Kwargs[k]))
					}
					if len(seed.rawKeywords) > 0 || len(raw) > 0 {
						x.rawKeywords = swapKeyword(json.RawMessage(encode(seed.keywords())), k, value)
						if x.rawKeywords == nil {
							continue
						}
					}
					if emit(x) {
						return calls
					}
				}
			}
			for j, v := range other.Args {
				if !python && !sameScalarKind(v, seed.Args[j]) {
					continue
				}
				x := seed
				x.Args = append([]any{}, seed.Args...)
				x.Args[j] = v
				if emit(x) {
					return calls
				}
			}
		}
		if !python {
			continue
		}
		for _, in := range neighbors(seed) {
			if emit(in) {
				return calls
			}
		}
	}
	return calls
}

func sameScalarKind(a, b any) bool {
	// Compare numeric kinds without converting recorded integers to float64.
	kind := func(v any) byte {
		switch v.(type) {
		case string:
			return 's'
		case bool:
			return 'b'
		case int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64, float32, float64, json.Number:
			return 'n'
		}
		return 0
	}
	k := kind(a)
	return k != 0 && k == kind(b)
}

func (run *comparison) explore() {
	stats := &Exploration{}
	run.Exploration = stats
	start, changes := run.Compared, len(run.Changes)
	deadline, _ := run.ctx.Deadline()
	// Bound extra process launches as well as the number of proposed calls.
	launches := 0
	for round := 0; round < 3; round++ {
		for i := range run.Coverage {
			c := &run.Coverage[i]
			f := run.frontiers[c]
			if f == nil || c.Changes > 0 || launches >= 12 || time.Until(deadline) < time.Second || run.ctx.Err() != nil {
				continue
			}
			batch := f.next(c, min(24, run.options.MaxInputs-c.Inputs, 128-stats.Attempts))
			if len(batch) == 0 {
				continue
			}
			launches++
			stats.Attempts += len(batch)
			c.Inputs += len(batch)
			for _, candidate := range run.batch(Target{Path: c.Path, Name: c.Function, Inputs: batch}, c) {
				if run.ctx.Err() != nil {
					break
				}
				run.confirm(candidate)
			}
		}
	}
	stats.Compared = run.Compared - start
	stats.Changes = len(run.Changes) - changes
}
