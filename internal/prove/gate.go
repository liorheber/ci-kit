package prove

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/liorheber/ci-kit/internal/gitx"
)

// Gate binds required calls to a regular file in the resolved base commit.
// Line numbers refer to that blob, even when the PR edits or deletes it.
type Gate struct {
	Path     string     `json:"path"`
	Blob     string     `json:"blob"`
	Scope    string     `json:"scope"`
	Status   string     `json:"status"`
	Required int        `json:"required"`
	Verified int        `json:"verified"`
	Cases    []GateCase `json:"cases"`
}

type GateCase struct {
	Replay   string          `json:"replay,omitempty"`
	Expected json.RawMessage `json:"expected,omitempty"`
	Actual   *Outcome        `json:"actual,omitempty"`
	Line     int             `json:"line"`
	Path     string          `json:"path"`
	Function string          `json:"function"`
	Status   string          `json:"status"`
	Reason   string          `json:"reason,omitempty"`
}

type requirement struct {
	Case
	expected string
}

func (r *Report) loadGate(o Options) ([]requirement, error) {
	if o.Gate == "" {
		return nil, nil
	}
	if o.Sequence || o.Replay != "" {
		return nil, errors.New("--gate cannot be combined with --sequence or --replay; put ordered steps in each required call")
	}
	if !filepath.IsLocal(o.Gate) || filepath.ToSlash(filepath.Clean(o.Gate)) != o.Gate || strings.ContainsAny(o.Gate, "\\:\x00\r\n") {
		return nil, errors.New("--gate expects a repository-relative file in the base commit")
	}
	entry, err := gitx.Run(o.Cwd, "--literal-pathspecs", "ls-tree", "--full-tree", "-lz", r.Base, "--", o.Gate)
	if err != nil {
		return nil, err
	}
	header, path, _ := strings.Cut(entry, "\t")
	meta := strings.Fields(header)
	if len(meta) != 4 || (meta[0] != "100644" && meta[0] != "100755") || path != o.Gate+"\x00" {
		return nil, errors.New("--gate requires a regular file committed on the base revision")
	}
	size, err := strconv.Atoi(meta[3])
	if err != nil || size < 1 || size > 8<<20 {
		return nil, errors.New("--gate requires a nonempty file up to 8 MiB")
	}
	raw, err := gitx.Run(o.Cwd, "cat-file", "blob", meta[2])
	if err != nil || len(raw) != size {
		return nil, errors.New("could not read --gate from base commit")
	}
	g := &Gate{Path: o.Gate, Blob: meta[2], Scope: "contract+discovery", Status: "preview"}
	if o.RecordedOnly {
		g.Scope = "listed_calls"
	}
	var required []requirement
	seen := map[string]int{}
	perTarget := map[string]int{}
	for line := 1; len(raw) > 0; line++ {
		var text string
		text, raw, _ = strings.Cut(raw, "\n")
		if strings.TrimSpace(text) == "" {
			continue
		}
		req, ok := parseRequirement([]byte(text))
		if !ok {
			return nil, fmt.Errorf("--gate line %d: invalid call or expectation", line)
		}
		k := req.Path + "\x00" + req.Function
		key := k + "\x00" + inputKey(req.Input)
		if other := seen[key]; other != 0 {
			return nil, fmt.Errorf("--gate lines %d and %d repeat a call", other, line)
		}
		seen[key] = line
		perTarget[k]++
		if perTarget[k] > o.MaxInputs {
			return nil, fmt.Errorf("--gate line %d exceeds --max-inputs for this function", line)
		}
		required = append(required, req)
		g.Cases = append(g.Cases, GateCase{Line: line, Path: req.Path, Function: req.Function, Status: "pending"})
	}
	if len(required) == 0 {
		return nil, errors.New("--gate requires at least one call")
	}
	g.Required = len(required)
	r.Gate = g
	return required, nil
}

// Preserve nested JSON argument order. Reject duplicate names, including
// escaped spellings, before decoding into a map or binding to Go fields.
func uniqueJSON(dec *json.Decoder, depth int) bool {
	if depth > 64 {
		return false
	}
	token, err := dec.Token()
	if err != nil {
		return false
	}
	switch token {
	case json.Delim('{'):
		seen := map[string]bool{}
		for dec.More() {
			k, err := dec.Token()
			key, ok := k.(string)
			if err != nil || !ok || seen[key] || !uniqueJSON(dec, depth+1) {
				return false
			}
			seen[key] = true
		}
	case json.Delim('['):
		for dec.More() {
			if !uniqueJSON(dec, depth+1) {
				return false
			}
		}
	default:
		return true
	}
	_, err = dec.Token()
	return err == nil
}

func parseRequirement(raw []byte) (requirement, bool) {
	var req requirement
	var fields map[string]json.RawMessage
	if len(raw) > 65536 || !utf8.Valid(raw) || json.Unmarshal(raw, &fields) != nil {
		return req, false
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	if !uniqueJSON(d, 0) {
		return req, false
	}
	for k := range fields {
		switch k {
		case "path", "function", "args", "kwargs", "setup", "prior_args", "typed", "prepare", "then", "receiver", "observe", "expect":
		default:
			return req, false
		}
	}
	if expected, ok := fields["expect"]; ok {
		var v map[string]any
		dec := json.NewDecoder(bytes.NewReader(expected))
		dec.UseNumber()
		if dec.Decode(&v) != nil || (v["kind"] != "return" && v["kind"] != "throw") {
			return req, false
		}
		if _, ok := v["value"]; !ok {
			return req, false
		}
		for key := range v {
			if key != "kind" && key != "value" && key != "after" {
				return req, false
			}
		}
		req.expected = encode(Outcome{Kind: v["kind"].(string), Value: v["value"], After: v["after"]})
		delete(fields, "expect")
	}
	b, err := json.Marshal(fields)
	if err != nil || json.Unmarshal(b, &req.Case) != nil {
		return req, false
	}
	req.Source = "contract"
	return req, req.validate() == nil
}

// Run every required call on its own before generated inputs. A successful
// batch on another input cannot compensate for a missing or unstable case.
func (run *comparison) checkRequired(required []requirement, keys map[string]int) {
	for i, req := range required {
		if run.ctx.Err() != nil {
			return
		}
		row := &run.Gate.Cases[i]
		c := &run.Coverage[keys[req.Path+"\x00"+req.Function]]
		t := Target{Path: req.Path, Name: req.Function, Inputs: []Input{req.Input}}
		c.Inputs++
		run.track(c, t.Inputs)
		results, reason := pair(run.ctx, run.roots, t, t.Inputs)
		if reason == "" {
			x := candidate{c, req.Input, results[0][0], results[1][0]}
			reason = run.checkResult(req, t, x, row)
		}
		if reason != "" {
			row.Status, row.Reason = "incomplete", reason
			row.Replay = run.replayCommand(t, req.Input)
			run.skip(t, reason, 1)
		}
	}
}

func (run *comparison) checkResult(req requirement, t Target, x candidate, row *GateCase) string {
	b, a := x.before, x.after
	if b.opaque || a.opaque {
		return "opaque_argument_state"
	}
	if b.Kind == "timeout" || a.Kind == "timeout" {
		return "contract_timeout"
	}
	if !supported(b) {
		return "contract_base_unavailable"
	}
	if !supported(a) && a.Kind != "missing" {
		return "contract_head_unavailable"
	}
	if !run.repeatable(t, x) {
		return "unstable_or_unconfirmed"
	}
	if encode(b) != encode(a) {
		run.addChange(t, x)
		row.Status = "changed"
	} else {
		fresh := collectLineHits(run.ctx, b, a, plainJS(t.Path))
		if b.Kind == "return" {
			run.frontiers[x.coverage].observe(req.Input, fresh)
			run.verifyCaller(t, req.Input, b, a)
			run.keepGoExample(x.coverage, req.Input, b, a)
		}
		run.count(x.coverage, req.Input)
		row.Status = "unchanged"
	}
	if req.expected != "" && encode(b) != req.expected {
		row.Expected, row.Actual = json.RawMessage(req.expected), &b
		return "contract_base_mismatch"
	}
	if req.expected == "" && b.Kind != "return" {
		row.Actual = &b
		return "contract_unexpected_error"
	}
	run.Gate.Verified++
	return ""
}

func (g *Gate) finish(r *Report) {
	if g == nil {
		return
	}
	for i := range g.Cases {
		if g.Cases[i].Status == "pending" {
			g.Cases[i].Status = "incomplete"
			g.Cases[i].Reason = "time_budget"
		}
	}
	switch {
	case len(r.Changes) > 0:
		g.Status = "blocked"
	case r.Status == "unchanged" && g.Verified == g.Required:
		g.Status = "passed"
	default:
		g.Status = "incomplete"
		if r.Status == "unchanged" {
			r.Status = "partial"
		}
	}
}

// Export the original witness, including ordered arguments. Validate the
// whole row with the same decoder used by the gate before writing it.
func saveContract(cwd, path string, changes []Change) error {
	return writePrivateCalls(cwd, path, len(changes), func(i int) ([]byte, error) {
		change := changes[i]
		c := Case{change.Path, change.Function, change.Input}
		c.Source = ""
		b, err := json.Marshal(c)
		if err != nil {
			return nil, err
		}
		outcome, err := json.Marshal(change.Before)
		if err != nil {
			return nil, err
		}
		b = append(b[:len(b)-1], `,"expect":`...)
		b = append(b, outcome...)
		b = append(b, '}')
		req, ok := parseRequirement(b)
		if !ok || change.Before.opaque || change.After.opaque || req.expected != string(outcome) || inputKey(req.Input) != inputKey(c.Input) {
			return nil, fmt.Errorf("--save-contract: change %d cannot be represented as a required call", i+1)
		}
		return b, nil
	})
}
