// Package prove compares calls against two committed snapshots of a trusted repository.
package prove

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"
)

type Options struct {
	Sandbox                                                   string
	Cwd, Base, Head, Inputs, Replay, Description, SaveInputs  string
	Trust, DryRun, RecordedOnly, IncludeRejected, NodeModules bool
	Timeout                                                   time.Duration
	MaxInputs                                                 int
}

type Target struct {
	Path, Name string
	Inputs     []Input
}

type Input struct {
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
	Kind  string `json:"kind"`
	Value any    `json:"value"`
	After any    `json:"after,omitempty"`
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

type Report struct {
	Command     string         `json:"command"`
	OK          bool           `json:"ok"`
	Status      string         `json:"status"`
	Base        string         `json:"base"`
	Head        string         `json:"head"`
	Files       []string       `json:"files"`
	Targets     int            `json:"targets"`
	Compared    int            `json:"compared"`
	Sources     map[string]int `json:"sources"`
	Changes     []Change       `json:"changes"`
	Skipped     []Skip         `json:"skipped"`
	SavedInputs int            `json:"saved_inputs,omitempty"`
	DurationMS  int64          `json:"duration_ms"`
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

func (c Case) validate() error {
	if !filepath.IsLocal(c.Path) || filepath.ToSlash(filepath.Clean(c.Path)) != c.Path || strings.ContainsAny(c.Path, "\\\x00\r\n") || strings.ContainsAny(c.Function, "\x00\r\n") || c.Function == "" || c.Args == nil {
		return errors.New("expected repository-relative path, function and args array")
	}
	if _, ok := language(c.Path); !ok {
		return fmt.Errorf("unsupported file %q", c.Path)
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
