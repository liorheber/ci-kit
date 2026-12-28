package license

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/liorheber/ci-kit/internal/githubx"
)

type Notices struct {
	Path     string `json:"path"`
	Included int    `json:"included"`
	Missing  int    `json:"missing"`
}

// Preserve the complete source text, never reconstructed terms or model output.
// Indented Markdown keeps embedded HTML, fences and links inert.
func (r Report) writeNotices(cwd, path string) (*Notices, error) {
	dest := path
	if !filepath.IsAbs(dest) {
		dest = filepath.Join(cwd, path)
	}
	f, err := os.OpenFile(dest, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return nil, fmt.Errorf("create notices draft (choose a new file): %w", err)
	}
	w := bufio.NewWriter(f)
	n := &Notices{Path: path}
	fmt.Fprintln(w, "# Third-party notices (draft)")
	fmt.Fprintln(w, "\nCheck these local files and resolve missing terms before distribution.")
	for _, g := range r.Gaps {
		fmt.Fprintln(w, "\nCoverage gap · "+githubx.EscapeMarkdownInline(clean(g)))
	}
	for _, d := range r.Dependencies {
		fmt.Fprintln(w, "\n## "+githubx.EscapeInlineCode(clean(d.label()))+"\n")
		if d.Issue != "" || d.Text == "" || sensitive(d.Text) || sensitive(d.Notice) {
			n.Missing++
			fmt.Fprintln(w, "Review required. No usable local license and notice set for this package.")
			continue
		}
		n.Included++
		fmt.Fprintln(w, "Source · "+githubx.EscapeInlineCode(clean(d.Source)))
		for _, body := range []string{d.Text, d.Notice} {
			if body == "" {
				continue
			}
			fmt.Fprintln(w, "\n    "+strings.ReplaceAll(strings.ReplaceAll(strings.ReplaceAll(body, "\r\n", "\n"), "\r", "\n"), "\n", "\n    "))
		}
	}
	if err := errors.Join(w.Flush(), f.Close()); err != nil {
		os.Remove(dest)
		return nil, fmt.Errorf("write notices draft: %w", err)
	}
	return n, nil
}
