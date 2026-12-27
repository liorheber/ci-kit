// Package release prepares evidence-linked release notes from committed changes.
package release

import (
	"net/http"

	"github.com/liorheber/ci-kit/internal/changefacts"
	"github.com/liorheber/ci-kit/internal/review"
)

type Options struct {
	Transport                                    http.RoundTripper
	Edits, Migrations                            []string
	Cwd, Repo, Since, Head, Audience, Tag, Token string
	PR                                           int
	Check, Draft, Labels, Remember, History      bool
	Review                                       review.Options
}
type Scope struct {
	Base  string `json:"base"`
	Head  string `json:"head"`
	Since string `json:"since"`
	Repo  string `json:"repo,omitempty"`
	PR    int    `json:"pr,omitempty"`
}
type Change struct {
	facts           []changefacts.Fact
	preview         []previewPoint
	proposal        *docProposal
	delta           string
	originalEdit    string
	migrationEdited bool
	SHA             string     `json:"sha"`
	PR              int        `json:"pr,omitempty"`
	Title           string     `json:"title"`
	Kind            string     `json:"kind"` // feature, fix, change, internal, docs
	Files           []string   `json:"files"`
	Evidence        []Evidence `json:"evidence"`
	Breaking        bool       `json:"breaking"`
	Migration       string     `json:"migration,omitempty"`
	Flag            string     `json:"flag,omitempty"`
	Deprecated      string     `json:"deprecated,omitempty"`
	Documented      bool       `json:"documented"`
	RevertedBy      string     `json:"reverted_by,omitempty"`
	Excluded        string     `json:"excluded,omitempty"`
	Group           string     `json:"group,omitempty"`
	Note            string     `json:"note,omitempty"`
	Source          string     `json:"source,omitempty"`
	Labels          []string   `json:"labels"`
	Truncated       bool       `json:"truncated,omitempty"`
}
type Evidence struct {
	Path   string `json:"path"`
	Line   int    `json:"line,omitempty"`
	SHA    string `json:"sha"`
	Detail string `json:"detail"` // short human wording, no code or secrets
}

// Entry keeps every source commit even when several changes share a headline.
type Entry struct {
	Section string   `json:"section"`
	Text    string   `json:"text"`
	Sources []string `json:"sources"`
}
type Finding struct {
	SHA    string `json:"sha"`
	Reason string `json:"reason"`
	Fix    string `json:"fix"`
}
type Quality struct {
	Ready        bool      `json:"ready"`
	Included     int       `json:"included"`
	Reverted     int       `json:"reverted"`
	Breaking     int       `json:"breaking"`
	Documented   int       `json:"documented"`
	WithEvidence int       `json:"with_evidence"`
	Blockers     []Finding `json:"blockers"`
}
type Report struct {
	Review   []ReviewStep `json:"review"`
	Comment  string       `json:"comment,omitempty"`
	Command  string       `json:"command"`
	OK       bool         `json:"ok"`
	Scope    Scope        `json:"scope"`
	Tag      string       `json:"tag,omitempty"`
	Audience string       `json:"audience"`
	Changes  []Change     `json:"changes"`
	Entries  []Entry      `json:"entries"`
	Quality  Quality      `json:"quality"`
	Notes    string       `json:"notes"`
	Analysis *Analysis    `json:"analysis,omitempty"`
	Memory   *Memory      `json:"memory,omitempty"`
	Actions  []string     `json:"actions"`
	DraftURL string       `json:"draft_url,omitempty"`
}
