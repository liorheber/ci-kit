package prove

import "strings"

// Only use configurations from local generation. Never copy recordings,
// typed descriptors or operations chosen by a model.
func (p *aiPlan) addSetup(i int, in Input) {
	if in.Source != "generated" || in.Typed || len(p.setups[i]) >= 8 {
		return
	}
	var setup Input
	if in.Observe != nil || len(in.Prepare)+len(in.Then) > 0 {
		for _, op := range append(in.Prepare[:len(in.Prepare):len(in.Prepare)], in.Then...) {
			if len(op.Invoke) > 0 || len(op.Kwargs) > 0 || (op.Function != "" && string(op.Args) != "[]") {
				return
			}
		}
		setup = Input{Prepare: in.Prepare, Then: in.Then, Observe: in.Observe}
	} else if name, ok := in.Kwargs["$new"].(string); ok && strings.HasPrefix(name, "New") && len(in.Args) > 0 {
		ctor, ok := in.Args[0].([]any)
		if !ok || len(ctor) > 4 {
			return
		}
		setup = Input{Kwargs: map[string]any{"$new": name}, Args: []any{ctor}}
		if observer, ok := in.Kwargs["$observe"].(string); ok {
			setup.Kwargs["$observe"] = observer
		}
	} else if name, ok := in.Kwargs["$writer"].(string); ok && strings.HasPrefix(name, "New") {
		setup = Input{Kwargs: map[string]any{"$writer": name}}
	} else {
		return
	}
	for _, prev := range p.setups[i] {
		if inputKey(prev) == inputKey(setup) {
			return
		}
	}
	p.setups[i] = append(p.setups[i], setup)
}

func configureProposal(c Coverage, setup, in Input) (Input, bool) {
	switch {
	case strings.HasSuffix(c.Path, ".py") && (setup.Observe != nil || len(setup.Prepare)+len(setup.Then) > 0):
		in.Prepare, in.Then, in.Observe = setup.Prepare, setup.Then, setup.Observe
	case strings.HasSuffix(c.Path, ".go") && setup.Kwargs["$new"] != nil && len(setup.Args) == 1 && len(in.Args) > 0:
		if in.Args[0] != nil && encode(in.Args[0]) != "{}" {
			return Input{}, false
		}
		in.Args = append([]any{setup.Args[0]}, in.Args[1:]...)
		in.Kwargs = setup.Kwargs
	case strings.HasSuffix(c.Path, ".go") && setup.Kwargs["$writer"] != nil && len(in.Args) > 0:
		// Never discard supplied field values.
		if in.Args[0] != nil && encode(in.Args[0]) != "{}" {
			return Input{}, false
		}
		in.Kwargs, in.Args = setup.Kwargs, in.Args[1:]
	default:
		return Input{}, false
	}
	return in, (Case{c.Path, c.Function, in}).validate() == nil
}

// Direct proposals have priority. Count extra calls separately.
func (run *comparison) configuredCalls(p *aiPlan, i int, direct []Input, stats *AIRound) []Input {
	c := &run.Coverage[i]
	batch := direct
	for _, setup := range p.setups[i] {
		for _, in := range direct {
			if stats.Configured >= 24 || c.Inputs >= run.options.MaxInputs {
				return batch
			}
			configured, ok := configureProposal(*c, setup, in)
			if !ok {
				continue
			}
			key := inputKey(configured)
			if p.seen[i][key] {
				continue
			}
			p.seen[i][key] = true
			batch = append(batch, configured)
			stats.Configured++
			c.Inputs++
		}
	}
	return batch
}
