package prove

import (
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// A setup choice is scoped to one target. It never becomes a comparison
// target, and no recorded input or adapter output contributes a name.
type fxSetup struct {
	Path        string `json:"path"`
	Target      string `json:"target"`
	Function    string `json:"function,omitempty"`
	Constructor string `json:"constructor,omitempty"`
}

type fxMember struct{ owner, name string }

var (
	fxInstancePy = regexp.MustCompile(`^\s*(?:async\s+)?def\s+([A-Za-z]\w*)\s*\(\s*self\s*[,)]`)
	fxInstanceJS = regexp.MustCompile(`^\s*(?:public\s+)?(?:async\s+)?([A-Za-z][\w$]*)\s*\(`)
)

// Keep only ordinary instance signatures retained by the context filters.
// Reject nested Python functions, decorated methods and static JS members.
func fxMemberAt(path string, src []fxLine, n int) (fxMember, bool) {
	l := src[n]
	if l.name == "" || len(l.name) > 96 || l.name == "constructor" || l.name == "prototype" || strings.HasPrefix(l.name, "_") {
		return fxMember{}, false
	}
	member := fxMember{l.owner, l.name}
	if filepath.Ext(path) == ".go" {
		return member, l.owner == "" && strings.HasPrefix(l.name, "New")
	}
	if l.owner == "" || strings.HasPrefix(l.owner, "_") {
		return fxMember{}, false
	}
	expr := fxInstanceJS
	switch filepath.Ext(path) {
	case ".py":
		expr = fxInstancePy
	case ".js", ".jsx", ".mjs", ".cjs", ".ts", ".mts", ".cts":
	default:
		return fxMember{}, false
	}
	match := expr.FindStringSubmatch(l.mask)
	if len(match) != 2 || match[1] != l.name {
		return fxMember{}, false
	}
	for j := n - 1; j >= 1; j-- {
		prev := strings.TrimSpace(src[j].mask)
		if prev == "" {
			continue
		}
		if strings.HasPrefix(prev, "@") {
			return fxMember{}, false
		}
		break
	}
	return member, true
}

// Make a bounded menu only from declarations present in both revisions.
// Go additionally needs a locally discovered, compatible factory.
func (p *aiPlan) stateMenu(targets []Coverage, allowed map[string]int) []fxSetup {
	var menu []fxSetup
	for _, t := range targets {
		owner, _, ok := strings.Cut(t.Function, ".")
		if !ok || strings.HasPrefix(owner, "_") {
			continue
		}
		i, ok := allowed[t.Path+"\x00"+t.Function]
		if !ok {
			continue
		}
		start := len(menu)
		for _, member := range p.members[t.Path] {
			option := fxSetup{Path: t.Path, Target: t.Function}
			switch filepath.Ext(t.Path) {
			case ".go":
				if member.owner != "" || !slices.ContainsFunc(p.setups[i], func(in Input) bool {
					return in.Kwargs["$new"] == member.name
				}) {
					continue
				}
				option.Constructor = member.name
			case ".py":
				if strings.TrimSuffix(owner, "()") != member.owner {
					continue
				}
				option.Function = owner + "." + member.name
			default:
				if member.owner != owner || !strings.HasPrefix(t.Function, owner+".prototype.") {
					continue
				}
				option.Function = owner + ".prototype." + member.name
			}
			if option.Function == t.Function || slices.Contains(menu, option) {
				continue
			}
			menu = append(menu, option)
			if len(menu) >= 32 {
				return menu
			}
			if len(menu)-start == 8 {
				break
			}
		}
	}
	return menu
}

func sameFXReceiver(c Case, step SetupCall) bool {
	if strings.Contains(c.Function, "().") || strings.Contains(c.Function, ".prototype.") {
		if len(c.Args) == 0 || len(step.Args) == 0 {
			return false
		}
		if strings.Contains(c.Function, ".prototype.") && !strings.HasPrefix(encode(c.Args[0]), "[") {
			return false
		}
		return encode(c.Args[0]) == encode(step.Args[0])
	}
	return true
}

// executePair leaves the failed side's prefix intact. Never return the
// thrown value or claim a comparison of the final call.
func (run *comparison) fxSetupFailure(c *Coverage, t Target, in Input, reason string, results [2][]Outcome) {
	c.obstacle(reason)
	f := run.proposalFeedback(t, in)
	if f == nil {
		return
	}
	f.Status = reason
	side := 0
	if reason == "head_prior_call_failed" {
		side = 1
	}
	prefix := results[side]
	for i, out := range prefix[:min(len(prefix), len(in.Setup)+len(in.PriorArgs))] {
		if out.Kind != "return" {
			f.SetupStep = i + 1
			f.Rejection = rejectionKind(t.Path, out)
			break
		}
	}
}
