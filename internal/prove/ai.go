package prove

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"time"

	"github.com/liorheber/ci-kit/internal/review"
)

// Chooser returns untrusted proposals. Never include recorded calls or
// runtime output in its request.
type Chooser func(context.Context, []byte) ([]string, error)

type AIReport struct {
	Agent      string    `json:"agent,omitempty"`
	StopReason string    `json:"stop_reason,omitempty"`
	Eligible   int       `json:"eligible_targets"`
	Exercised  int       `json:"exercised_targets"`
	Provider   string    `json:"provider"`
	Model      string    `json:"model"`
	Status     string    `json:"status"`
	Rounds     []AIRound `json:"rounds"`
}

type AIRound struct {
	Issue       string         `json:"issue,omitempty"`
	Strategy    string         `json:"strategy,omitempty"`
	Inspected   int            `json:"inspected_files,omitempty"`
	Feedback    []callFeedback `json:"feedback,omitempty"`
	Configured  int            `json:"configured,omitempty"`
	Proposed    int            `json:"proposed"`
	Rejected    int            `json:"rejected"`
	Duplicates  int            `json:"duplicates"`
	Limited     int            `json:"limited"`
	Accepted    int            `json:"accepted"`
	Compared    int            `json:"compared"`
	Changes     int            `json:"changes"`
	SelectionMS int64          `json:"selection_ms"`
	DurationMS  int64          `json:"duration_ms"`
}

func configureChooser(o *Options) error {
	if o.Agent != "" && (!o.AI || o.Agent != "fx" || o.LLM == "off") {
		return errors.New("--agent requires fx, --ai and an enabled input model")
	}
	if !o.AI {
		if o.LLM != "" || o.Model != "" {
			return errors.New("--llm and --model require --ai")
		}
		return nil
	}
	if o.DryRun || o.RecordedOnly || o.Sequence || o.Replay != "" {
		return errors.New("--ai cannot be used with --dry-run, --recorded-only, --sequence or --replay")
	}
	if o.Agent == "fx" {
		return configureFX(o)
	}
	if o.AIRounds < 1 || o.AIRounds > 3 {
		return errors.New("--ai-rounds must be between 1 and 3")
	}
	if o.LLM == "off" {
		if o.DecisionProvider == "" || o.DecisionProvider == "off" || o.Model != "" {
			return errors.New("--llm off requires an enabled --decision-provider and no --model")
		}
		o.Choose = nil
		return nil
	}
	o.LLM, o.Model = chooserDefaults(o.LLM, o.Model)
	if review.Sensitive(o.Model) {
		return errors.New("invalid model name")
	}
	if o.Choose == nil {
		var err error
		o.Choose, err = NewChooser(o.LLM, o.Model)
		return err
	}
	return nil
}

func (in Input) speculative() bool {
	return in.Source == "generated" || in.Source == "ai" || in.Source == "proposed"
}

func inputKey(in Input) string {
	return encode([]any{in.Args, in.keywords(), in.PriorArgs, in.Setup, in.Typed, in.Prepare, in.Then, in.Receiver, in.Observe})
}

// Feedback is parallel to previous. Only describe direct proposals from
// this provider. Never copy runtime values, error strings or local setup.
type callFeedback struct {
	SetupStep int    `json:"setup_step,omitempty"`
	Rejection string `json:"rejection,omitempty"`
	Status    string `json:"status"`
	Base      []int  `json:"base,omitempty"`
	Head      []int  `json:"head,omitempty"`
}

type aiRequest struct {
	Feedback []callFeedback `json:"feedback,omitempty"`
	Round    int            `json:"round"`
	Excerpts []aiExcerpt    `json:"excerpts"`
	Targets  []Coverage     `json:"targets"`
	Observed []LineCoverage `json:"observed,omitempty"`
	Previous []Case         `json:"previous,omitempty"`
}

type aiPlan struct {
	members  map[string][]fxMember
	menu     []fxSetup
	callers  map[string]aiExcerpt
	feedback []callFeedback
	setups   map[int][]Input
	source   map[string]aiExcerpt
	targets  []int
	seen     map[int]map[string]bool
	previous []Case
}

func prepareAI(excerpts []aiExcerpt) *aiPlan {
	p := &aiPlan{setups: map[int][]Input{}, source: map[string]aiExcerpt{}, seen: map[int]map[string]bool{}}
	for _, e := range excerpts {
		p.source[e.Path] = e
	}
	return p
}

var targetName = regexp.MustCompile(`^[\pL_$][\pL\pM\pN_$]*(?:\(\))?(?:\.[\pL_$][\pL\pM\pN_$]*)*$`)

// A user recording alone must never add a target to a model request.
func (p *aiPlan) register(t Target, i int) {
	if _, ok := p.source[t.Path]; !ok || len(p.targets) >= 32 || p.seen[i] != nil ||
		len(t.Name) > 160 || !targetName.MatchString(t.Name) || review.Sensitive(t.Name) {
		return
	}
	// Dynamic exports can be computed from arbitrary runtime data. Only
	// transmit names grounded in the already filtered source excerpt.
	e := p.source[t.Path]
	words := map[string]bool{"prototype": true, "default": true}
	for _, line := range append(e.Base[:len(e.Base):len(e.Base)], e.Head...) {
		for _, word := range identifier.FindAllString(line, -1) {
			words[word] = true
		}
	}
	for _, word := range identifier.FindAllString(t.Name, -1) {
		if !words[word] {
			return
		}
	}
	p.targets = append(p.targets, i)
	p.seen[i] = map[string]bool{}
}

func (p *aiPlan) remember(i int, inputs []Input) {
	if seen := p.seen[i]; seen != nil {
		for _, in := range inputs {
			seen[inputKey(in)] = true
			p.addSetup(i, in)
		}
	}
}

func (run *comparison) request(p *aiPlan, round int) (aiRequest, map[string]int) {
	req := aiRequest{Round: round, Previous: p.previous, Feedback: p.feedback}
	allowed := map[string]int{}
	paths := map[string]bool{}
	for _, i := range p.targets {
		c := run.Coverage[i]
		if c.Inputs >= run.options.MaxInputs {
			continue
		}
		allowed[c.Path+"\x00"+c.Function] = i
		// Caller identities can originate outside the filtered files.
		c.EnteredVia = nil
		req.Targets = append(req.Targets, c)
		if !paths[c.Path] {
			req.Excerpts = append(req.Excerpts, p.source[c.Path])
			paths[c.Path] = true
		}
	}
	for _, hit := range lineCoverage(run.ctx) {
		if paths[hit.Path] {
			hit.VerifiedCaller = nil
			hit.Base = hit.Base[:min(128, len(hit.Base))]
			hit.Head = hit.Head[:min(128, len(hit.Head))]
			req.Observed = append(req.Observed, hit)
		}
	}
	return req, allowed
}

func (run *comparison) assist(p *aiPlan) {
	a := &AIReport{Provider: run.options.LLM, Model: run.options.Model, Status: "complete", Rounds: []AIRound{}}
	run.AI = a
	for n := 1; n <= run.options.AIRounds; n++ {
		req, allowed := run.request(p, n)
		if n == 1 {
			a.Eligible = len(allowed)
		}
		if len(allowed) == 0 {
			if n == 1 {
				a.Status = "no_eligible_targets"
			}
			break
		}
		data, err := json.Marshal(req)
		if err != nil || len(data) > 64<<10 || review.Sensitive(string(data)) {
			a.Status = "context_excluded"
			break
		}
		// Reserve time for execution and uninstrumented rechecks.
		deadline, _ := run.ctx.Deadline()
		remaining := time.Until(deadline)
		if remaining < time.Second {
			a.Status = "budget"
			break
		}
		start := time.Now()
		ctx, cancel := context.WithTimeout(run.ctx, min(25*time.Second, remaining/2))
		calls, err := run.options.Choose(ctx, data)
		expired := ctx.Err() != nil
		cancel()
		stats := AIRound{SelectionMS: time.Since(start).Milliseconds(), Proposed: len(calls)}
		if expired {
			a.Status = "selection_timeout"
		} else if err != nil {
			a.Status = "provider_failed"
		} else {
			run.tryCalls(p, allowed, calls, &stats)
			if stats.Rejected > 0 {
				run.skip(Target{}, "ai_invalid_input", stats.Rejected)
			}
			if stats.Limited > 0 {
				run.skip(Target{}, "ai_input_limit", stats.Limited)
			}
			if run.ctx.Err() != nil {
				a.Status = "budget"
			}
		}
		stats.DurationMS = time.Since(start).Milliseconds()
		a.Rounds = append(a.Rounds, stats)
		if a.Status != "complete" || len(calls) == 0 || stats.Changes > 0 && run.allChanged(p) {
			break
		}
	}
	for _, c := range run.Coverage {
		if c.AICompared > 0 {
			a.Exercised++
		}
	}
	if a.Status == "complete" && run.Sources["ai"] == 0 {
		a.Status = "no_new_comparisons"
	}
	if a.Status != "complete" {
		run.skip(Target{}, "ai_"+a.Status, 1)
	}
}

func (run *comparison) allChanged(p *aiPlan) bool {
	for _, i := range p.targets {
		if run.Coverage[i].Changes == 0 {
			return false
		}
	}
	return true
}

func (run *comparison) tryCalls(p *aiPlan, allowed map[string]int, calls []string, stats *AIRound) {
	run.responding = p
	defer func() { run.responding = nil }()
	batches := map[int][]Input{}
	var order []int
	if len(calls) > 12 {
		stats.Limited = len(calls) - 12
		calls = calls[:12]
	}
	for _, s := range calls {
		var c Case
		var valid bool
		if run.options.Agent == "fx" {
			c, valid = fxStateCall(s, allowed, p.menu)
		} else {
			c, valid = aiCall(s)
		}
		i, ok := allowed[c.Path+"\x00"+c.Function]
		if !valid || !ok {
			stats.Rejected++
			continue
		}
		key := inputKey(c.Input)
		if p.seen[i][key] {
			stats.Duplicates++
			continue
		}
		if run.Coverage[i].Inputs >= run.options.MaxInputs {
			stats.Limited++
			continue
		}
		p.seen[i][key] = true
		if batches[i] == nil {
			order = append(order, i)
		}
		batches[i] = append(batches[i], c.Input)
		run.Coverage[i].Inputs++
		stats.Accepted++
		// Only repeat proposals originating from this same provider.
		if len(encode(c)) <= 512 || run.options.Agent == "fx" {
			p.previous = append(p.previous, c)
			p.feedback = append(p.feedback, callFeedback{Status: "unconfirmed"})
		}
	}
	compared, changes := run.Compared, len(run.Changes)
	var pending []candidate
	for _, i := range order {
		if run.ctx.Err() != nil {
			break
		}
		c := &run.Coverage[i]
		t := Target{Path: c.Path, Name: c.Function}
		direct := batches[i]
		if run.options.Agent == "fx" {
			direct = nil
			for _, in := range batches[i] {
				if !in.Typed && len(in.Setup)+len(in.PriorArgs) == 0 && in.Kwargs["$new"] == nil {
					direct = append(direct, in)
					continue
				}
				// Sequence expansion requires its own fresh pair. Never
				// attach inferred configuration to a structured proposal.
				if run.ctx.Err() != nil {
					break
				}
				t.Inputs = []Input{in}
				pending = append(pending, run.batch(t, c)...)
			}
		}
		if len(direct) > 0 && run.ctx.Err() == nil {
			t.Inputs = run.configuredCalls(p, i, direct, stats)
			pending = append(pending, run.batch(t, c)...)
		}
	}
	for _, x := range pending {
		if run.ctx.Err() != nil {
			break
		}
		run.confirm(x)
	}
	stats.Compared = run.Compared - compared
	stats.Changes = len(run.Changes) - changes
}

// The model cannot select typed constructors, setup steps, follow-up
// operations or source labels. Reject duplicate keys and aliases.
func aiCall(s string) (Case, bool) {
	var c Case
	if len(s) > 4096 || review.Sensitive(s) {
		return c, false
	}
	dec := json.NewDecoder(strings.NewReader(s))
	dec.UseNumber()
	if !aiValue(dec, 0) || json.Unmarshal([]byte(s), &c) != nil || c.validate() != nil {
		return Case{}, false
	}
	if c.Kwargs != nil && !strings.HasSuffix(c.Path, ".py") {
		return Case{}, false
	}
	c.Source = "ai"
	return c, true
}

func aiValue(dec *json.Decoder, depth int) bool {
	if depth > 12 {
		return false
	}
	token, err := dec.Token()
	if err != nil {
		return false
	}
	// Also check decoded strings. JSON escapes can hide sensitive text
	// from the check on the original line.
	if s, ok := token.(string); ok {
		return !review.Sensitive(s)
	}
	switch token {
	case json.Delim('{'):
		seen := map[string]bool{}
		for dec.More() {
			k, err := dec.Token()
			key, ok := k.(string)
			if err != nil || !ok || seen[key] || review.Sensitive(key) {
				return false
			}
			seen[key] = true
			if depth == 0 && key != "path" && key != "function" && key != "args" && key != "kwargs" {
				return false
			}
			if !aiValue(dec, depth+1) {
				return false
			}
		}
	case json.Delim('['):
		for dec.More() {
			if !aiValue(dec, depth+1) {
				return false
			}
		}
	default:
		return true
	}
	_, err = dec.Token()
	return err == nil
}

func (run *comparison) proposalFeedback(t Target, in Input) *callFeedback {
	p := run.responding
	if p == nil || in.Source != "ai" {
		return nil
	}
	key := inputKey(in)
	for i, prev := range p.previous {
		if prev.Path != t.Path || prev.Function != t.Name || inputKey(prev.Input) != key {
			continue
		}
		return &p.feedback[i]
	}
	return nil
}

// Include only validated edited line numbers from the proposal's own file.
// As with aggregate coverage, the guest cannot choose the path or send text.
func (run *comparison) feedback(t Target, in Input, status string, before, after Outcome) {
	f := run.proposalFeedback(t, in)
	if f == nil {
		return
	}
	f.Status = status
	if status == "base_rejected" && run.options.Agent == "fx" {
		f.Rejection = rejectionKind(t.Path, before)
	}
	trace, ok := run.ctx.Value(lineTraceKey{}).(*lineTrace)
	if !ok || status == "base_rejected" {
		return
	}
	for side, out := range [2]Outcome{before, after} {
		var lines []int
		seen := map[int]bool{}
		for _, hit := range out.lines {
			if trace.seen[side][hit] && trace.files[side][hit[0]].Path == t.Path && !seen[hit[1]] {
				lines = append(lines, hit[1])
				seen[hit[1]] = true
				if len(lines) == 16 {
					break
				}
			}
		}
		if side == 0 {
			f.Base = lines
		} else {
			f.Head = lines
		}
	}
}
