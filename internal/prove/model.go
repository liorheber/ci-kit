// Package prove compares calls against two committed snapshots of a trusted repository.
package prove

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

type Options struct {
	Agent                                                     string
	fxPath                                                    string
	planner                                                   inputModel
	SaveContract                                              string
	Gate                                                      string
	Explore, Minimize                                         bool
	DecisionProvider, DecisionModel                           string
	SharePRBody                                               bool
	AI                                                        bool
	LLM, Model                                                string
	AIRounds                                                  int
	Choose                                                    Chooser
	ResolveJS                                                 bool
	GoImport                                                  string
	Sequence                                                  bool
	Record, Chosen, Proposals                                 string
	Sandbox, HeadSandbox                                      string
	Cwd, Base, Head, Inputs, Replay, Description, SaveInputs  string
	Trust, DryRun, RecordedOnly, IncludeRejected, NodeModules bool
	Timeout                                                   time.Duration
	MaxInputs                                                 int
}

type Target struct {
	Indirect   bool
	Path, Name string
	Inputs     []Input
}

type SetupCall struct {
	rawKeywords json.RawMessage
	Function    string         `json:"function"`
	Args        []any          `json:"args"`
	Kwargs      map[string]any `json:"kwargs,omitempty"`
}

// Operation configures a Python receiver or observes a call result. Keep argument
// bytes intact so dict order survives the report and exact replay.
type Operation struct {
	Invoke   json.RawMessage `json:"invoke,omitempty"`
	Property string          `json:"property,omitempty"`
	Function string          `json:"function,omitempty"`
	Args     json.RawMessage `json:"args,omitempty"`
	Kwargs   json.RawMessage `json:"kwargs,omitempty"`
}

type Input struct {
	Observe     *Operation      `json:"observe,omitempty"`
	Receiver    json.RawMessage `json:"receiver,omitempty"`
	Typed       bool            `json:"typed,omitempty"`
	Prepare     []Operation     `json:"prepare,omitempty"`
	Then        []Operation     `json:"then,omitempty"`
	rawKeywords json.RawMessage
	Setup       []SetupCall `json:"setup,omitempty"`
	// Step is reserved for the internal adapter wire format.
	Step      string         `json:"step,omitempty"`
	PriorArgs [][]any        `json:"prior_args,omitempty"`
	Args      []any          `json:"args"`
	Kwargs    map[string]any `json:"kwargs,omitempty"`
	Source    string         `json:"source,omitempty"`
}

type Case struct {
	Path     string `json:"path"`
	Function string `json:"function"`
	Input
}

type Outcome struct {
	entered []int
	opaque  bool
	lines   []LineHit
	Kind    string `json:"kind"`
	Value   any    `json:"value"`
	After   any    `json:"after,omitempty"`
}

type Change struct {
	Path      string  `json:"path"`
	Function  string  `json:"function"`
	Input     Input   `json:"input"`
	Before    Outcome `json:"before"`
	After     Outcome `json:"after"`
	Replay    string  `json:"replay"`
	Mentioned *bool   `json:"mentioned"`
	Evidence  string  `json:"evidence,omitempty"`
}

type Skip struct {
	Path     string `json:"path"`
	Function string `json:"function,omitempty"`
	Reason   string `json:"reason"`
	Count    int    `json:"count"`
}

// Coverage counts pairs actually compared, not merely generated inputs.
type Coverage struct {
	Rejections map[string]int  `json:"rejections,omitempty"`
	Obstacles  map[string]int  `json:"obstacles,omitempty"`
	EnteredVia *CallerEvidence `json:"entered_via,omitempty"`
	AICompared int             `json:"ai_compared,omitempty"`
	Path       string          `json:"path"`
	Function   string          `json:"function"`
	Inputs     int             `json:"inputs"`
	Compared   int             `json:"compared"`
	Changes    int             `json:"changes"`
}

type Report struct {
	SavedContract   int            `json:"saved_contract,omitempty"`
	Gate            *Gate          `json:"gate,omitempty"`
	ProposalsLoaded int            `json:"proposals_loaded,omitempty"`
	BaseImage       string         `json:"base_image,omitempty"`
	HeadImage       string         `json:"head_image,omitempty"`
	Reductions      []Reduction    `json:"reductions,omitempty"`
	Exploration     *Exploration   `json:"exploration,omitempty"`
	Decisions       *Decisions     `json:"decisions,omitempty"`
	BaseProject     *ProjectPlan   `json:"base_project,omitempty"`
	HeadProject     *ProjectPlan   `json:"head_project,omitempty"`
	AI              *AIReport      `json:"ai,omitempty"`
	InputChecks     []InputCheck   `json:"input_checks,omitempty"`
	LineCoverage    []LineCoverage `json:"line_coverage,omitempty"`
	Edits           []Edit         `json:"edits,omitempty"`
	Coverage        []Coverage     `json:"coverage"`
	Exercised       int            `json:"exercised"`
	Command         string         `json:"command"`
	OK              bool           `json:"ok"`
	Status          string         `json:"status"`
	Base            string         `json:"base"`
	Head            string         `json:"head"`
	Files           []string       `json:"files"`
	Targets         int            `json:"targets"`
	Compared        int            `json:"compared"`
	Sources         map[string]int `json:"sources"`
	Changes         []Change       `json:"changes"`
	Skipped         []Skip         `json:"skipped"`
	SavedInputs     int            `json:"saved_inputs,omitempty"`
	DurationMS      int64          `json:"duration_ms"`
}

func (r *Report) skip(t Target, reason string, n int) {
	for i, s := range r.Skipped {
		if s.Path == t.Path && s.Function == t.Name && s.Reason == reason {
			r.Skipped[i].Count += n
			return
		}
	}
	r.Skipped = append(r.Skipped, Skip{t.Path, t.Name, reason, n})
}

type adapter struct {
	find func(context.Context, string, string, []int) ([]Target, error)
	run  func(context.Context, string, Target, []Input) ([]Outcome, error)
}

func language(path string) (adapter, bool) {
	switch filepath.Ext(path) {
	case ".java":
		return adapter{javaTargets, javaRun}, true
	case ".py":
		return adapter{pythonTargets, pythonRun}, true
	case ".go":
		return adapter{goTargets, goRun}, true
	case ".js", ".cjs", ".mjs", ".ts", ".cts", ".mts":
		return adapter{jsTargets, jsRun}, true
	}
	return adapter{}, false
}

func encode(v any) string { b, _ := json.Marshal(v); return string(b) }

var publicMember = regexp.MustCompile(`^[\pL][\pL\pM\pN_]*$`)

func (c Case) validate() error {
	if !filepath.IsLocal(c.Path) || filepath.ToSlash(filepath.Clean(c.Path)) != c.Path || strings.ContainsAny(c.Path, "\\\x00\r\n") || strings.ContainsAny(c.Function, "\x00\r\n") || c.Function == "" || c.Args == nil {
		return errors.New("expected repository-relative path, function and args array")
	}
	if _, ok := language(c.Path); !ok {
		return fmt.Errorf("unsupported file %q", c.Path)
	}
	if len(c.Receiver) > 0 {
		var fields map[string]json.RawMessage
		if filepath.Ext(c.Path) != ".py" || !c.Typed || json.Unmarshal(c.Receiver, &fields) != nil || (fields["$new"] == nil && fields["$subclass"] == nil && fields["$class"] == nil) || strings.HasPrefix(c.Function, "_") || strings.ContainsAny(c.Function, ".() ") {
			return errors.New("receiver needs typed:true, a $new, $class or $subclass descriptor, and one public method")
		}
		if len(c.Prepare) > 0 && (fields["$class"] != nil || fields["$subclass"] != nil) {
			return errors.New("prepare requires an instance, not a class")
		}
	}
	ext := filepath.Ext(c.Path)
	js := ext != ".py" && ext != ".go" && ext != ".java"
	if ext == ".java" && (c.Typed || len(c.Kwargs) > 0) {
		return errors.New("Java requires plain positional arguments")
	}
	if op := c.Observe; op != nil {
		owner, method, qualified := strings.Cut(c.Function, ".")
		if ext != ".py" || len(c.Then) > 0 || !qualified || !publicMember.MatchString(method) || strings.TrimSuffix(owner, "()") == "" ||
			len(op.Kwargs)+len(op.Invoke) > 0 || (op.Property == "") == (op.Function == "") || (op.Function != "" && string(op.Args) != "[]") || (op.Property != "" && len(op.Args) > 0) || !publicMember.MatchString(op.Function+op.Property) {
			return errors.New("observe requires a Python instance method and one public property or zero-argument method without then")
		}
	}
	if len(c.Prepare) > 0 && ext != ".py" {
		return errors.New("prepare requires Python")
	}
	if len(c.Prepare) > 0 {
		owner, method, qualified := strings.Cut(c.Function, ".")
		owner = strings.TrimSuffix(owner, "()")
		if len(c.Prepare) > 8 || len(c.Setup)+len(c.PriorArgs) > 0 || (!qualified && len(c.Receiver) == 0) || qualified && (owner == "" || method == "" || strings.ContainsAny(method, ".() ") || strings.HasPrefix(method, "_")) {
			return errors.New("prepare requires a single public Python instance method, up to eight operations and no setup or prior_args")
		}
	}
	if len(c.Then) > 8 {
		return errors.New("at most 8 follow-up operations per call")
	}
	for _, op := range append(c.Prepare[:len(c.Prepare):len(c.Prepare)], c.Then...) {
		if js {
			if len(op.Invoke) == 0 || op.Invoke[0] != '[' || op.Function != "" || len(op.Args)+len(op.Kwargs) > 0 || strings.HasPrefix(op.Property, "_") || strings.ContainsAny(op.Property, ".() \x00\r\n") {
				return errors.New("JavaScript and TypeScript follow-ups require an invoke array and optional public property")
			}
			continue
		}
		if ext != ".py" || len(op.Invoke) > 0 {
			return errors.New("invoke requires JavaScript or TypeScript, method and property follow-ups require Python")
		}
		property := op.Property != "" && op.Function == "" && len(op.Args)+len(op.Kwargs) == 0
		method := op.Property == "" && op.Function != "" && len(op.Args) > 0 && op.Args[0] == '[' && (len(op.Kwargs) == 0 || op.Kwargs[0] == '{')
		name := op.Function + op.Property
		if (!property && !method) || strings.HasPrefix(name, "_") || strings.ContainsAny(name, ".() \x00\r\n") {
			return errors.New("prepare and then require a public property or function with args")
		}
	}
	if c.Step != "" || (len(c.Setup) > 0 && len(c.PriorArgs) > 0) {
		return errors.New("use setup or prior_args, not both or a raw step")
	}
	if len(c.Setup) > 32 {
		return errors.New("at most 32 setup calls per case")
	}
	for _, step := range c.Setup {
		if step.Args == nil || step.Function == "" || strings.ContainsAny(step.Function, "\x00\r\n") {
			return errors.New("setup requires function and args for each call")
		}
	}
	if len(c.PriorArgs) > 32 {
		return errors.New("at most 32 prior calls per case")
	}
	for _, args := range c.PriorArgs {
		if args == nil {
			return errors.New("prior_args must contain argument arrays")
		}
	}
	if len(encode(c)) > 32768 {
		return errors.New("case exceeds 32 KiB")
	}
	return nil
}
