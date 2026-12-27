package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"reflect"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

type summary struct {
	Exploration       *exploration   `json:"exploration,omitempty"`
	ProposalsLoaded   int            `json:"proposals_loaded,omitempty"`
	ProposalsCompared int            `json:"proposals_compared,omitempty"`
	AIRounds          int            `json:"ai_rounds,omitempty"`
	AIExercised       int            `json:"cases_with_model_comparisons,omitempty"`
	InputPolicy       string         `json:"input_policy"`
	ImagesSHA256      string         `json:"images_sha256,omitempty"`
	IndexSHA256       string         `json:"index_sha256"`
	Indexed           int            `json:"indexed"`
	Excluded          int            `json:"oracle_excluded"`
	InfraErrors       int            `json:"runner_errors"`
	Confirmed         int            `json:"confirmed_bugs"`
	Sources           map[string]int `json:"confirmed_by_source"`
	Hits              int            `json:"hits"`
	Misses            int            `json:"misses"`
	Controls          int            `json:"controls"`
	Noisy             int            `json:"noisy_controls"`
	Unresolved        int            `json:"unresolved_controls"`
	InvalidReplays    int            `json:"invalid_replays"`
	Timeouts          int            `json:"timeouts"`
	Recall            *float64       `json:"recall"`
	Noise             *float64       `json:"observed_noise"`
	UpperNoise        *float64       `json:"worst_case_noise"`
	P50               int64          `json:"p50_ms"`
	P95               int64          `json:"p95_ms"`
	Pass              bool           `json:"pass"`
}

type setupCall struct {
	Function string         `json:"function"`
	Args     []any          `json:"args"`
	Kwargs   map[string]any `json:"kwargs,omitempty"`
}

type call struct {
	ordered   json.RawMessage
	Receiver  map[string]any   `json:"receiver,omitempty"`
	Typed     bool             `json:"typed,omitempty"`
	Prepare   []map[string]any `json:"prepare,omitempty"`
	Then      []map[string]any `json:"then,omitempty"`
	Setup     []setupCall      `json:"setup,omitempty"`
	PriorArgs [][]any          `json:"prior_args,omitempty"`
	Args      []any            `json:"args"`
	Kwargs    map[string]any   `json:"kwargs,omitempty"`
}

// The order of object arguments can affect execution. Keep the exact field
// values for judging and replay comparisons. Source labels differ on replay.
func (c *call) UnmarshalJSON(data []byte) error {
	type plain call
	var parsed plain
	if err := decode(data, &parsed); err != nil {
		return err
	}
	var fields map[string]json.RawMessage
	if err := decode(data, &fields); err != nil {
		return err
	}
	delete(fields, "source")
	delete(fields, "path")
	delete(fields, "function")
	var err error
	parsed.ordered, err = json.Marshal(fields)
	*c = call(parsed)
	return err
}

func (c call) MarshalJSON() ([]byte, error) {
	if len(c.ordered) > 0 {
		return c.ordered, nil
	}
	type plain call
	return json.Marshal(plain(c))
}

type change struct {
	Path     string         `json:"path"`
	Function string         `json:"function"`
	Input    call           `json:"input"`
	Before   map[string]any `json:"before"`
	After    map[string]any `json:"after"`
	Replay   string         `json:"replay"`
}
type selectionReport struct {
	Provider string `json:"provider"`
	Status   string `json:"status"`
	Rounds   []struct {
		Compared int `json:"compared"`
	} `json:"rounds"`
}
type exploration struct {
	Attempts int `json:"attempts"`
	Compared int `json:"compared"`
	Changes  int `json:"changes"`
}

func (r report) validExploration(enabled bool) bool {
	e := r.Exploration
	if !enabled || r.Status == "no_targets" {
		return e == nil
	}
	if e == nil || e.Attempts < 0 || e.Attempts > 128 || e.Changes < 0 || e.Changes > e.Compared || e.Compared > e.Attempts {
		return false
	}
	// Extra calls are charged as generated. A proposal cannot also be
	// counted as a comparison from exploration.
	generated, proposed := r.Sources["generated"], r.Sources["proposed"]
	return e.Compared <= generated && proposed >= 0 && proposed <= r.Compared && generated <= r.Compared-proposed &&
		e.Changes <= len(r.Changes) && len(r.Changes)-e.Changes <= r.Compared-e.Compared
}

type report struct {
	Targets         int              `json:"targets"`
	Exercised       int              `json:"exercised"`
	Coverage        []coverage       `json:"coverage"`
	Exploration     *exploration     `json:"exploration,omitempty"`
	ProposalsLoaded int              `json:"proposals_loaded,omitempty"`
	Sources         map[string]int   `json:"sources,omitempty"`
	AI              *selectionReport `json:"ai,omitempty"`
	Command         string           `json:"command"`
	Base            string           `json:"base"`
	Head            string           `json:"head"`
	Status          string           `json:"status"`
	Compared        int              `json:"compared"`
	Changes         []change         `json:"changes"`
}

type target struct{ path, function string }

type coverage struct {
	Path     string `json:"path"`
	Function string `json:"function"`
	Inputs   int    `json:"inputs"`
	Compared int    `json:"compared"`
	Changes  int    `json:"changes"`
}

// A count of comparisons alone cannot establish a clean control. Reconcile
// both independent totals and require each witness to have a matching row.
func (r report) validCoverage() bool {
	if r.Targets != len(r.Coverage) || r.Compared <= 0 || r.Changes == nil || len(r.Changes) > r.Compared {
		return false
	}
	remaining := r.Compared
	for _, n := range r.Sources {
		if n < 0 || n > remaining {
			return false
		}
		remaining -= n
	}
	if remaining != 0 {
		return false
	}
	remaining = r.Compared
	counts := make(map[target]int, len(r.Coverage))
	exercised, changes := 0, 0
	for _, row := range r.Coverage {
		k := target{row.Path, row.Function}
		if _, duplicate := counts[k]; duplicate || k.path == "" || k.function == "" ||
			row.Compared < 0 || row.Compared > row.Inputs || row.Compared > remaining ||
			row.Changes < 0 || row.Changes > row.Compared {
			return false
		}
		if row.Compared > 0 {
			exercised++
		}
		remaining -= row.Compared
		counts[k] = row.Changes
		changes += row.Changes
	}
	if remaining != 0 || exercised != r.Exercised || changes != len(r.Changes) ||
		(r.Status == "unchanged" && exercised != r.Targets) {
		return false
	}
	for _, c := range r.Changes {
		k := target{c.Path, c.Function}
		if counts[k] == 0 {
			return false
		}
		counts[k]--
	}
	return true
}

// The driver supplies no recordings or contracts. Only the initial
// comparison can use a chooser, and only under its precommitted policy.
func (row entry) acceptsSources(r report) bool {
	if (row.AIRounds == 0 && r.AI != nil) || (row.ProposalCount == nil && r.ProposalsLoaded != 0) {
		return false
	}
	for source, n := range r.Sources {
		if n == 0 {
			continue
		}
		switch {
		case source == "generated" || source == "test":
		case source == "ai" && row.AIRounds > 0:
		case source == "proposed" && row.ProposalCount != nil:
		case source == "chosen" && row.SelectionMS != nil && row.AIRounds == 0 && row.ProposalCount == nil:
		default:
			return false
		}
	}
	return true
}

const budget = 120 * time.Second

var revision = regexp.MustCompile("^(?:[a-f0-9]{40}|[a-f0-9]{64})$")

func invoke(run runner, req request, limit time.Duration) (response, error) {
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()
	r, err := run(ctx, req)
	if ctx.Err() != nil {
		return response{}, ctx.Err()
	}
	return r, err
}

func evaluate(rows []entry, run runner) summary {
	s := summary{InputPolicy: "default", Indexed: len(rows), Sources: map[string]int{}}
	if len(rows) > 0 && rows[0].SelectionMS != nil {
		s.InputPolicy = "default+chosen"
		if rows[0].ProposalCount != nil {
			s.InputPolicy = "default+proposals"
		} else if rows[0].AIRounds > 0 {
			s.InputPolicy = "default+frozen-model"
			s.AIRounds = rows[0].AIRounds
		}
	}
	if len(rows) > 0 && rows[0].Explore {
		s.InputPolicy += "+explore"
		s.Exploration = &exploration{}
	}
	var durations []int64
	seen := map[string]bool{}
	for _, row := range rows {
		p, err := invoke(run, request{Task: "verify", ID: row.ID}, 10*time.Minute)
		if err != nil {
			s.InfraErrors++
			continue
		}
		if p.BaseTest == "" || p.HeadTest == "" {
			s.InfraErrors++
			continue
		}
		if p.BaseTest != "pass" || (*row.Control && p.HeadTest != "pass") || (!*row.Control && p.HeadTest != "assertion_failed") {
			s.Excluded++
			continue
		}
		key := p.Base + ":" + p.Head
		if !revision.MatchString(p.Base) || !revision.MatchString(p.Head) || len(p.Base) != len(p.Head) ||
			p.Base == p.Head || seen[key] || seen[p.Head+":"+p.Base] {
			s.InfraErrors++
			continue
		}
		seen[key] = true
		if *row.Control {
			s.Controls++
		} else {
			s.Confirmed++
			s.Sources[row.Source]++
		}
		argv := []string{"ci-kit", "prove", "--trust", "--base", p.Base, "--head", p.Head}
		// All public images in an assisted run contain only their own
		// precommitted calls. Charge selection time even on controls and misses.
		var selection time.Duration
		layout := row.layout()
		initial := append(argv, layout...)
		if row.Explore {
			initial = append(initial, "--explore")
		}
		if row.SelectionMS != nil {
			selection = time.Duration(min(*row.SelectionMS, budget.Milliseconds())) * time.Millisecond
			if row.ProposalCount != nil {
				if *row.ProposalCount > 0 {
					initial = append(initial, "--proposals", "/opt/proposals.jsonl")
				}
			} else if row.AIRounds > 0 {
				initial = append(initial, "--ai", "--llm", "claude-cli", "--ai-rounds", strconv.Itoa(row.AIRounds))
			} else {
				initial = append(initial, "--chosen", "/opt/choices.jsonl")
			}
		}
		start := time.Now()
		var got response
		if selection >= budget {
			err = context.DeadlineExceeded
		} else {
			got, err = invoke(run, request{Task: "run", ID: row.ID, Argv: append(initial, "--json")}, budget-selection)
		}
		elapsed := selection + time.Since(start)
		r := got.Report
		if err != nil || r.Status == "timeout" || elapsed >= budget {
			if elapsed >= budget || r.Status == "timeout" {
				s.Timeouts++
			} else {
				s.InfraErrors++
			}
			elapsed = budget
		}
		// An error or lack of coverage cannot improve the measured latency.
		valid := err == nil && got.Exit != nil && r.Command == "prove" && r.Base == p.Base &&
			r.Head == p.Head && r.validCoverage()
		if err == nil && r.Command == "prove" {
			if !r.validExploration(row.Explore) {
				s.InfraErrors++
				valid = false
			} else if e := r.Exploration; e != nil {
				s.Exploration.Attempts += e.Attempts
				s.Exploration.Compared += e.Compared
				s.Exploration.Changes += e.Changes
			}
		}
		if row.ProposalCount != nil && err == nil && r.Command == "prove" {
			// An explicit abstention costs selection time too. Only the initial
			// comparison sees the suggestions. Some may duplicate base calls.
			compared := r.Sources["proposed"]
			if r.ProposalsLoaded != *row.ProposalCount || compared < 0 || compared > r.ProposalsLoaded || compared > r.Compared || r.AI != nil {
				valid = false
				s.InfraErrors++
			} else {
				s.ProposalsLoaded += r.ProposalsLoaded
				s.ProposalsCompared += compared
			}
		}
		if err == nil && !row.acceptsSources(r) {
			s.InfraErrors++
			valid = false
		}
		if valid && row.AIRounds > 0 {
			// An absent or mismatched frozen response must never degrade
			// silently to default-only evaluation.
			a := r.AI
			if a == nil || a.Provider != "claude-cli" || len(a.Rounds) > row.AIRounds || a.Status == "" || a.Status == "provider_failed" {
				valid = false
				s.InfraErrors++
			} else {
				compared := 0
				for _, round := range a.Rounds {
					if round.Compared < 0 || round.Compared > r.Compared-compared {
						valid = false
						break
					}
					compared += round.Compared
				}
				if !valid || compared != r.Sources["ai"] {
					s.InfraErrors++
					valid = false
				} else if compared > 0 {
					s.AIExercised++
				}
				if r.Status == "unchanged" && (a.Status != "complete" || compared == 0) {
					valid = false
				}
			}
		}
		if valid {
			// A malformed result cannot count as fast even if the runner
			// returned immediately. Retain reports when counting noisy controls.
			if len(r.Changes) > 0 {
				valid = *got.Exit == 1 && (r.Status == "changed" || r.Status == "timeout")
			} else {
				valid = *got.Exit == 0 && r.Status == "unchanged"
			}
		}
		if !valid || r.Status == "timeout" {
			elapsed = budget
		}
		durations = append(durations, elapsed.Milliseconds())
		if *row.Control {
			if len(r.Changes) > 0 || (got.Exit != nil && *got.Exit == 1) {
				s.Noisy++
			} else if !valid {
				s.Unresolved++
			}
			continue
		}
		if !valid || len(r.Changes) == 0 {
			continue
		}
		if s.hit(run, row.ID, argv, layout, r) {
			s.Hits++
		}
	}
	s.finish(durations)
	return s
}

// A hit requires the exact same call and both outcomes in a fresh replay,
// plus an independent match to the hidden assertion. A generic diff is insufficient.
func (s *summary) hit(run runner, id string, argv, layout []string, r report) bool {
	ctx, cancel := context.WithTimeout(context.Background(), budget)
	defer cancel()
	for _, c := range r.Changes {
		if ctx.Err() != nil {
			s.Timeouts++
			break
		}
		token, ok := checkedReplay(argv, c, layout...)
		if !ok {
			s.InvalidReplays++
			continue
		}
		args := append(argv, "--replay", token)
		args = append(args, layout...)
		a, err := run(ctx, request{Task: "run", ID: id, Argv: append(args, "--json")})
		re := a.Report
		if ctx.Err() != nil {
			s.Timeouts++
			break
		}
		if err != nil {
			s.InfraErrors++
			continue
		}
		if a.Exit == nil || *a.Exit != 1 || re.Command != "prove" || re.Base != r.Base || re.Head != r.Head ||
			re.Status != "changed" || re.Compared != 1 || re.Sources["replay"] != 1 || !re.validCoverage() ||
			re.Exploration != nil || re.ProposalsLoaded != 0 || re.AI != nil ||
			len(re.Changes) != 1 || !reflect.DeepEqual(c, re.Changes[0]) {
			s.InvalidReplays++
			continue
		}
		result, err := run(ctx, request{Task: "judge", ID: id, Witness: &c})
		if ctx.Err() != nil {
			s.Timeouts++
			break
		}
		if err != nil {
			s.InfraErrors++
			continue
		}
		if result.Relevant {
			return true
		}
	}
	return false
}

func checkedReplay(argv []string, c change, layout ...string) (string, bool) {
	prefix := strings.Join(argv, " ") + " --replay "
	// Trust only the frozen index. Never add flags found in candidate output.
	command := c.Replay
	if len(layout) > 0 {
		stripped, ok := strings.CutSuffix(command, " "+strings.Join(layout, " "))
		if !ok {
			return "", false
		}
		command = stripped
	}
	token, ok := strings.CutPrefix(command, prefix)
	if !ok || len(token) > 44000 || strings.ContainsAny(token, "\r\n") || c.Path == "" || c.Function == "" || c.Input.Args == nil || reflect.DeepEqual(c.Before, c.After) {
		return "", false
	}
	if len(c.Input.Setup)+len(c.Input.PriorArgs) > 32 || len(c.Input.Setup) > 0 && len(c.Input.PriorArgs) > 0 {
		return "", false
	}
	for _, step := range c.Input.Setup {
		if step.Function == "" || step.Args == nil {
			return "", false
		}
	}
	for _, o := range []map[string]any{c.Before, c.After} {
		if _, ok := o["value"]; !ok || (o["kind"] != "return" && o["kind"] != "throw" && o["kind"] != "missing") {
			return "", false
		}
	}
	b, err := base64.RawURLEncoding.Strict().DecodeString(token)
	var witness struct {
		Path     string `json:"path"`
		Function string `json:"function"`
	}
	var input call
	if err != nil || decode(b, &witness) != nil || decode(b, &input) != nil || witness.Path != c.Path || witness.Function != c.Function {
		return "", false
	}
	if c.Input.ordered == nil {
		input.ordered = nil
	}
	return token, reflect.DeepEqual(input, c.Input)
}

func ratio(n, d int) *float64 {
	if d == 0 {
		return nil
	}
	v := float64(n) / float64(d)
	return &v
}
func (s *summary) finish(times []int64) {
	s.Misses = s.Confirmed - s.Hits
	s.Recall = ratio(s.Hits, s.Confirmed)
	s.Noise = ratio(s.Noisy, s.Controls)
	s.UpperNoise = ratio(s.Noisy+s.Unresolved, s.Controls)
	if len(times) == 0 {
		return
	}
	sort.Slice(times, func(i, j int) bool { return times[i] < times[j] })
	s.P50 = times[len(times)/2]
	s.P95 = times[(len(times)*95-1)/100]
	s.Pass = s.InfraErrors == 0 && s.Confirmed >= 300 && len(s.Sources) == 3 && s.Controls >= 100 &&
		s.Hits*10 >= s.Confirmed*9 && (s.Noisy+s.Unresolved)*20 <= s.Controls && s.P50 < budget.Milliseconds()
}
