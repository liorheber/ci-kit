package release

import (
	"regexp"
	"strings"

	"github.com/liorheber/ci-kit/internal/diffparse"
	"github.com/liorheber/ci-kit/internal/review"
)

var (
	// Flag registrations are declarations. An arbitrary CLI example or
	// string containing --foo is not enough to infer a removed option.
	goOption       = regexp.MustCompile(`^(?:[\w.]+\s*:?=\s*)?[\w.]+\.(?:String|Bool|Int|Float64|Uint|Int64|Duration)(?:Var\([^,]+,|\()\s*"([a-zA-Z0-9][a-zA-Z0-9_-]+)"\s*,\s*(?:([0-9]+)\s*,)?`)
	cliOption      = regexp.MustCompile(`^[\w.]*(?:\.add_argument|\.option|\.requiredOption|\.flag)\(\s*["'](?:-\w,\s*)?--([a-zA-Z0-9][a-zA-Z0-9_-]+)\b`)
	featureGate    = regexp.MustCompile(`(?i)\b(?:featureFlags?\.isEnabled|flags?\.isEnabled|isFeatureEnabled|featureEnabled|featureFlag|feature\.enabled)\(\s*["']([\w.-]{1,80})["']`)
	numericSetting = regexp.MustCompile(`^(?:(?:const|let|var|export|static|final|public|private|readonly|int|long|double|protected)\s+)*["']?([A-Za-z_][\w.-]{1,80})["']?\s*(?:(?:[: ]\s*)?(?:int|number|float|uint|int64|float64)\s*)?(?::=|=|:)\s*([0-9]+(?:\.[0-9]+)?)(.*)$`)
	settingKey     = regexp.MustCompile(`(?i)default|(?:session|token|cookie|cache|auth).*(?:days|hours|seconds|ttl|duration|expiry|lifetime|timeout|maxage|max_age)|(?:^|_)ttl$`)
	scalarTail     = regexp.MustCompile(`^(?:\s*\*\s*(?:[0-9]+|time\.(?:Second|Minute|Hour|Millisecond)))*\s*[,;]?\s*$`)
	deprecatedAPI  = regexp.MustCompile(`(?i)^(?://+|#|/\*+|\*)\s*(?:@deprecated\b|deprecated:)`)
)

type signal struct {
	evidence         Evidence
	key, value, unit string
	removed          bool
}
type signalSet struct {
	declarations     []signal
	flag, deprecated Evidence
	flagName         string
	truncated        bool
}

func (s *signalSet) scan(p string, r revision, l diffparse.Line) {
	line := strings.TrimSpace(l.Text)
	if line == "" {
		return
	}
	ev := Evidence{Path: p, Line: l.NewLine, SHA: r.sha}
	removed := l.Kind == diffparse.KindDel
	if removed {
		ev.Line = l.OldLine
		ev.SHA = r.parent
	}
	if !removed && deprecatedAPI.MatchString(line) && s.deprecated.Path == "" {
		ev.Detail = "Added deprecation marker"
		s.deprecated = ev
	}
	if strings.HasPrefix(line, "//") || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "*") || strings.HasPrefix(line, "/*") {
		return
	}
	if !removed && s.flag.Path == "" {
		if m := featureGate.FindStringSubmatch(line); m != nil && review.Sanitize(m[1]) != "" {
			ev.Detail = "Uses feature flag " + m[1]
			s.flag, s.flagName = ev, strings.Clone(m[1])
		}
	}
	entry := signal{evidence: ev, removed: removed}
	if m := goOption.FindStringSubmatch(line); m != nil {
		entry.key, entry.value = "--"+m[1], m[2]
	} else if m := cliOption.FindStringSubmatch(line); m != nil {
		entry.key = "--" + m[1]
	} else {
		m := numericSetting.FindStringSubmatch(line)
		if m == nil || !settingKey.MatchString(m[1]) || !scalarTail.MatchString(m[3]) {
			return
		}
		entry.key, entry.value, entry.unit = m[1], m[2], strings.TrimRight(strings.TrimSpace(m[3]), ",;")
	}
	if len(entry.value) > 10 || review.Sanitize(entry.key) == "" {
		return
	}
	if len(s.declarations) >= 2048 {
		s.truncated = true
		return
	}
	s.declarations = append(s.declarations, entry)
}

func (s signalSet) finish(ch *Change) {
	ch.Truncated = ch.Truncated || s.truncated
	type pair struct{ before, after []signal }
	seen := map[string]*pair{}
	key := func(v signal) string {
		if strings.HasPrefix(v.key, "--") {
			return v.key
		}
		return v.evidence.Path + "\x00" + v.key
	}
	for _, v := range s.declarations {
		k := key(v)
		if seen[k] == nil {
			seen[k] = &pair{}
		}
		if v.removed {
			seen[k].before = append(seen[k].before, v)
		} else {
			seen[k].after = append(seen[k].after, v)
		}
	}
	for _, v := range s.declarations {
		if !v.removed {
			continue
		}
		changes := seen[key(v)]
		old, new := changes.before, changes.after
		ev := v.evidence
		switch {
		case len(new) == 0 && !ch.Truncated && strings.HasPrefix(v.key, "--"):
			ev.Detail = "Removed option " + v.key
		case len(old) == 1 && len(new) == 1 && new[0].value != "" && v.value != "" && new[0].value != v.value && new[0].unit == v.unit:
			ev = new[0].evidence
			ev.Detail = v.key + " changed from " + v.value + " to " + new[0].value
			if v.unit != "" {
				ev.Detail += " (" + v.unit + ")"
			}
		default:
			continue
		}
		ch.Breaking = true
		if len(ch.Evidence) < 8 {
			ch.Evidence = append(ch.Evidence, ev)
		} else {
			ch.Truncated = true
		}
	}
	if s.deprecated.Path != "" {
		if ch.Deprecated == "" {
			ch.Deprecated = "Deprecation marker added"
		}
		ch.Evidence = append(ch.Evidence, s.deprecated)
	}
	if s.flag.Path != "" {
		if ch.Flag == "" {
			ch.Flag = s.flagName
		}
		ch.Evidence = append(ch.Evidence, s.flag)
	}
}
