// Package license inventories locally available dependency terms and applies the
// repository's policy. It never installs packages or runs repository scripts.
package license

import (
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/liorheber/ci-kit/internal/config"
)

type Options struct {
	Cwd, Config, Base, Context, Provider, Notices string
	Require                                       []string
	Offline, AI, Strict                           bool
	MaxRequests                                   int
	Transport                                     http.RoundTripper
}

type Report struct {
	Command          string   `json:"command"`
	OK               bool     `json:"ok"`
	Status           string   `json:"status"`
	Config           string   `json:"config,omitempty"`
	Base             string   `json:"base,omitempty"`
	PolicyConfigured bool     `json:"policy_configured"`
	Strict           bool     `json:"strict"`
	Manifests        []string `json:"manifests"`
	Summary          Summary  `json:"summary"`
	Dependencies     []Result `json:"dependencies"`
	Gaps             []string `json:"gaps"`
	Decision         Decision `json:"decision"`
	Notices          *Notices `json:"notices,omitempty"`
}

type Summary struct {
	Total    int `json:"total"`
	Checked  int `json:"checked"`
	Allowed  int `json:"allowed"`
	Blocked  int `json:"blocked"`
	Review   int `json:"review"`
	Warnings int `json:"warnings"`
}

type Result struct {
	Dependency
	Status      string   `json:"status"`
	Reasons     []string `json:"reasons"`
	Checks      []Check  `json:"checks"`
	Obligations []string `json:"obligations"`
	Warnings    []string `json:"warnings"`
}

type Check struct {
	Requirement string   `json:"requirement"`
	Result      string   `json:"result"`
	Confidence  *float64 `json:"confidence,omitempty"`
	Evidence    string   `json:"evidence,omitempty"`
	Line        int      `json:"line,omitempty"`
}

func Run(o Options) (Report, error) {
	if o.AI && o.Offline {
		return Report{}, fmt.Errorf("choose either --offline or --ai")
	}
	switch o.Provider {
	case "", "auto":
	case "typesafe", "vercel":
		if !o.AI {
			return Report{}, fmt.Errorf("--provider requires --ai")
		}
	default:
		return Report{}, fmt.Errorf("--provider must be auto, typesafe or vercel")
	}
	if o.MaxRequests < 1 || o.MaxRequests > 500 {
		return Report{}, fmt.Errorf("--max-requests must be between 1 and 500")
	}
	if o.Base != "" && o.Notices != "" {
		return Report{}, fmt.Errorf("--notices needs a full inventory, omit --base")
	}
	cfg, path, err := config.Load(o.Cwd, o.Config)
	if err != nil {
		return Report{}, err
	}
	p := cfg.License
	if o.Context != "" {
		p.Context = o.Context
	}
	for _, q := range o.Require {
		if strings.TrimSpace(q) == "" {
			return Report{}, fmt.Errorf("--require needs a nonempty requirement")
		}
	}
	p.Requirements = append(p.Requirements, o.Require...)
	if err := p.ValidateLimits(); err != nil {
		return Report{}, err
	}
	if sensitive(p.Context) || sensitive(strings.Join(p.Requirements, "\n")) {
		return Report{}, fmt.Errorf("remove sensitive material from license context and requirements")
	}
	inv, err := Discover(o.Cwd, o.Base)
	if err != nil {
		return Report{}, err
	}
	r := evaluate(o, p, inv)
	r.Config = path
	if o.Notices != "" {
		r.Notices, err = r.writeNotices(o.Cwd, o.Notices)
		if err != nil {
			return Report{}, err
		}
	}
	return r, nil
}

func evaluate(o Options, p config.LicensePolicy, inv Inventory) Report {
	r := Report{Command: "license",
		PolicyConfigured: len(p.Allow)+len(p.Deny)+len(p.Requirements)+len(p.Obligations) > 0,
		Base:             inv.Base, Strict: o.Strict || p.Unknown == "fail",
		Manifests: inv.Manifests, Gaps: inv.Gaps, Dependencies: []Result{},
		Summary: Summary{Total: inv.Total, Checked: len(inv.Dependencies)}}
	engine := newEngine(o, p, &r.Decision)
	for _, d := range inv.Dependencies {
		item := engine.evaluate(d, o.Require)
		r.Summary.Warnings += len(item.Warnings)
		switch item.Status {
		case "allowed":
			r.Summary.Allowed++
		case "review":
			r.Summary.Review++
		case "blocked":
			r.Summary.Blocked++
		}
		r.Dependencies = append(r.Dependencies, item)
	}
	if r.Decision.Requests == 0 && r.Decision.SkipReason == "" {
		r.Decision.SkipReason = "no_eligible_text"
	}
	r.Status = "passed"
	if len(r.Gaps) > 0 || r.Summary.Review > 0 {
		r.Status = "review"
	}
	if r.Summary.Blocked > 0 {
		r.Status = "blocked"
	}
	r.OK = r.Status == "passed" || r.Status == "review" && !r.Strict
	return r
}

func (e *engine) evaluate(d Dependency, extra []string) Result {
	r := Result{Dependency: d, Status: "allowed", Reasons: []string{}, Checks: []Check{}, Obligations: []string{}, Warnings: []string{}}
	p := e.policy
	if slices.Contains(p.Deny, d.License) {
		r.Status = "blocked"
		r.Reasons = append(r.Reasons, "License is on the deny list.")
		return r
	}
	if d.Issue != "" {
		r.markReview(d.Issue)
		return r
	}
	approved := slices.Contains(p.Allow, d.License) && !d.Unverified
	if d.Unverified {
		r.Reasons = append(r.Reasons, "Local text differs from the recognized form. Identifier preapproval skipped.")
	}
	requirements := p.Requirements
	if approved {
		r.Reasons = append(r.Reasons, "Preapproved by license.allow.")
		requirements = extra
	}
	if len(requirements) == 0 && len(p.Obligations) == 0 {
		if !approved {
			r.markReview("No matching approval. Review the terms and set license.allow, license.deny or license.requirements.")
		}
		return r
	}
	checks, reason := e.check(d.Text, requirements)
	if reason != "" {
		r.markReview(reason)
		return r
	}
	r.Checks = checks
	for i, c := range checks {
		if c.Result == "uncertain" {
			r.markReview("Uncertain: " + c.Requirement)
			continue
		}
		if i < len(requirements) {
			if c.Result == "violated" {
				r.Status = "blocked"
				r.Reasons = append(r.Reasons, "Unmet requirement: "+c.Requirement)
			}
			continue
		}
		if c.Result == "required" {
			key := c.Requirement
			r.Obligations = append(r.Obligations, key)
			switch p.Obligations[key] {
			case "deny":
				r.Status = "blocked"
				r.Reasons = append(r.Reasons, "Prohibited obligation: "+key)
			case "warn":
				r.Warnings = append(r.Warnings, "Required obligation: "+key)
			}
		}
	}
	if !approved && len(requirements) == 0 && len(p.Allow) > 0 {
		r.markReview("No matching approval in license.allow.")
	}
	return r
}

func (r *Result) markReview(reason string) {
	if r.Status != "blocked" {
		r.Status = "review"
	}
	r.Reasons = append(r.Reasons, reason)
}
