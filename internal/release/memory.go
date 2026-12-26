package release

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"

	"github.com/liorheber/ci-kit/internal/review"
)

// Only maintainer edits can be reused as examples. A generated draft never
// becomes training evidence merely because a workflow ran twice.
type Correction struct {
	PR        int    `json:"pr,omitempty"`
	Base      string `json:"pr_base,omitempty"`
	Delta     string `json:"delta,omitempty"`
	SHA       string `json:"sha"`
	Audience  string `json:"audience"`
	Note      string `json:"note,omitempty"`
	Migration string `json:"migration,omitempty"`
}
type Snapshot struct {
	Head         string   `json:"head"`
	Base         string   `json:"base,omitempty"`
	Tag          string   `json:"tag,omitempty"`
	PR           int      `json:"pr,omitempty"`
	Audience     string   `json:"audience"`
	Entries      int      `json:"entries"`
	Blockers     int      `json:"blockers"`
	Deprecations []string `json:"deprecations,omitempty"`
}
type Memory struct {
	Version     int          `json:"version"`
	History     []Snapshot   `json:"history"`
	Corrections []Correction `json:"corrections"`
	revision    string
}

const maxSnapshots = 30
const maxEdits = 100

var fullSHA = regexp.MustCompile(`^([0-9a-f]{40}|[0-9a-f]{64})$`)

func audienceValid(s string) bool { return s == "internal" || s == "developers" || s == "customers" }

func loadMemory(api *remote) (*Memory, error) {
	data, rev, err := api.readMemory()
	if err != nil {
		return nil, err
	}
	if rev == "" && data == nil {
		return &Memory{Version: 1, History: []Snapshot{}, Corrections: []Correction{}}, nil
	}
	m := &Memory{revision: rev}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	invalid := errors.New("refusing to use unrecognized release memory on ci-kit-releases")
	if decoder.Decode(m) != nil || m.Version != 1 || m.History == nil || m.Corrections == nil || len(m.History) > maxSnapshots || len(m.Corrections) > maxEdits {
		return nil, invalid
	}
	for _, e := range m.Corrections {
		if e.PR < 0 || (e.PR > 0 && !fullSHA.MatchString(e.Base)) || (e.Delta != "" && (len(e.Delta) != 64 || !fullSHA.MatchString(e.Delta))) || !fullSHA.MatchString(e.SHA) || !audienceValid(e.Audience) || review.Sanitize(e.Note) != e.Note || review.Sanitize(e.Migration) != e.Migration {
			return nil, invalid
		}
	}
	for _, s := range m.History {
		if !fullSHA.MatchString(s.Head) || s.Base != "" && !fullSHA.MatchString(s.Base) || s.Tag != "" && !versionPattern.MatchString(s.Tag) || !audienceValid(s.Audience) || len(s.Deprecations) > 8 {
			return nil, invalid
		}
		for _, v := range s.Deprecations {
			if v != review.Sanitize(v) {
				return nil, invalid
			}
		}
	}
	return m, nil
}

func (m *Memory) apply(r *Report) []string {
	var examples []string
	migrated := make(map[string]bool)
	for _, e := range m.Corrections {
		if e.Audience != r.Audience {
			continue
		}
		if len(examples) < 3 && e.Note != "" {
			examples = append(examples, e.Note)
		}
		for i := range r.Changes {
			c := &r.Changes[i]
			sameScope := e.PR == r.Scope.PR && c.SHA == e.SHA && (e.PR == 0 || e.Base == r.Scope.Base)
			exactMerge := e.PR > 0 && r.Scope.PR == 0 && c.PR == e.PR && e.Delta != "" && c.delta == e.Delta
			if (sameScope || exactMerge) && c.Excluded == "" {
				if e.Note != "" && c.Source != "memory" {
					c.Note, c.Source = e.Note, "memory"
				}
				if e.Migration != "" && !migrated[c.SHA] {
					c.Migration = e.Migration
					migrated[c.SHA] = true
				}
			}
		}
	}
	return examples
}

func (m *Memory) record(r Report) {
	s := Snapshot{Head: r.Scope.Head, Base: r.Scope.Base, PR: r.Scope.PR, Tag: r.Tag, Audience: r.Audience, Entries: len(r.Entries), Blockers: len(r.Quality.Blockers)}
	for _, c := range r.Changes {
		if c.Deprecated != "" && c.Excluded == "" && len(s.Deprecations) < 8 {
			if text := review.Sanitize(c.Deprecated); text != "" {
				s.Deprecations = append(s.Deprecations, text)
			}
		}
		if c.Source != "editor" && !c.migrationEdited {
			continue
		}
		item := Correction{SHA: c.SHA, Audience: r.Audience, PR: r.Scope.PR}
		if r.Scope.PR > 0 {
			item.Base = r.Scope.Base
			item.Delta = c.delta
		}
		next := make([]Correction, 1, maxEdits)
		for _, old := range m.Corrections {
			if old.SHA == c.SHA && old.Audience == r.Audience && old.PR == item.PR && old.Base == item.Base {
				item = old
				continue
			}
			if len(next) < maxEdits {
				next = append(next, old)
			}
		}
		if c.Source == "editor" {
			item.Note = c.originalEdit
		}
		if c.migrationEdited {
			item.Migration = c.Migration
		}
		next[0] = item
		m.Corrections = next
	}
	next := []Snapshot{s}
	for _, old := range m.History {
		if old.Head == s.Head && old.Base == s.Base && old.Audience == s.Audience && old.PR == s.PR && old.Tag == s.Tag {
			continue
		}
		if len(next) < maxSnapshots {
			next = append(next, old)
		}
	}
	m.History = next
}

func (r *Report) save(api *remote) error {
	m := r.Memory
	before, _ := json.Marshal(m)
	m.record(*r)
	after, err := json.Marshal(m)
	if err != nil || len(after) > maxMemoryBytes {
		return fmt.Errorf("release history cannot fit in %s", memoryFile)
	}
	if bytes.Equal(before, after) {
		return nil
	}
	// Don't silently overwrite another editor's corrections on a racing write.
	return api.writeMemory(append(after, '\n'), m.revision)
}
