package prove

import "strings"

// Only use configurations from local generation. Never copy recordings,
// typed descriptors or operations chosen by a model.
func (p *aiPlan) addSetup(i int, in Input) {
	if in.Source != "generated" || in.Typed || len(p.setups[i]) >= 8 {
		return
	}
	var setup Input
	if len(in.Prepare)+len(in.Then) > 0 {
		for _, op := range append(in.Prepare[:len(in.Prepare):len(in.Prepare)], in.Then...) {
			if len(op.Invoke) > 0 || len(op.Kwargs) > 0 || (op.Function != "" && string(op.Args) != "[]") {
				return
			}
		}
		setup = Input{Prepare: in.Prepare, Then: in.Then}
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
	case strings.HasSuffix(c.Path, ".py") && len(setup.Prepare)+len(setup.Then) > 0:
		in.Prepare, in.Then = setup.Prepare, setup.Then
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
