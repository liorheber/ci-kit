package release

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"os/exec"
	"regexp"
	"strings"

	"github.com/liorheber/ci-kit/internal/changefacts"
	"github.com/liorheber/ci-kit/internal/gitx"
)

const maxChanges = 256

var (
	versionTag   = regexp.MustCompile(`^v?[0-9]+\.[0-9]+\.[0-9]+(?:[-+][0-9A-Za-z.+-]+)?$`)
	revertTarget = regexp.MustCompile(`(?m)^This reverts commit ([a-f0-9]{40}|[a-f0-9]{64})(?:\.|, reversing)$`)
)

type revision struct {
	sha, parent, title, body string
}

// Look only at the integration branch: a merge and its constituent commits
// must not both become notes. The extra entry is a possible range boundary.
func revisions(opt Options, scope *Scope) ([]revision, error) {
	tags := map[string]string{}
	if scope.Since != "" {
		base, err := gitx.ResolveSHA(opt.Cwd, scope.Since)
		if err != nil {
			return nil, fmt.Errorf("resolve release base (fetch tags and full history): %w", err)
		}
		scope.Base = base
	} else {
		refs, err := boundedHistory(opt.Cwd, "for-each-ref", "--sort=-version:refname", "--format=%(refname:strip=2) %(objectname) %(*objectname)", "refs/tags/")
		if err != nil {
			return nil, err
		}
		for _, entry := range strings.Split(refs, "\n") {
			parts := strings.Fields(entry)
			if len(parts) < 2 || !versionTag.MatchString(parts[0]) {
				continue
			}
			id := parts[len(parts)-1]
			if tags[id] == "" {
				tags[id] = parts[0]
			}
		}
	}
	raw, err := boundedHistory(opt.Cwd, "log", "--no-decorate", "--first-parent", "--no-show-signature", "--no-notes", "-z", "--format=%H%x00%P%x00%s%x00%b", fmt.Sprintf("--max-count=%d", maxChanges+1), scope.Head, "--")
	if err != nil {
		return nil, err
	}
	fields := strings.Split(strings.TrimSuffix(raw, "\x00"), "\x00")
	if len(fields)%4 != 0 {
		return nil, fmt.Errorf("invalid release history")
	}
	var revs []revision
	for len(fields) > 0 {
		id := fields[0]
		if tag := tags[id]; tag != "" {
			scope.Since, scope.Base = tag, id
		}
		if id == scope.Base {
			return revs, nil
		}
		parent, _, _ := strings.Cut(fields[1], " ")
		revs = append(revs, revision{id, parent, fields[2], fields[3]})
		fields = fields[4:]
	}
	if len(revs) > maxChanges {
		return nil, fmt.Errorf("release exceeds %d changes or base is outside the first-parent history, choose a closer --since", maxChanges)
	}
	if scope.Base != "" {
		return nil, fmt.Errorf("--since must be a first-parent ancestor of --head, fetch full history and check the selected refs")
	}
	shallow, err := gitx.Run(opt.Cwd, "rev-parse", "--is-shallow-repository")
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(shallow) != "false" {
		return nil, fmt.Errorf("no release base in shallow history, fetch tags and full history or specify --since")
	}
	scope.Since = "initial"
	return revs, nil
}

func collect(opt Options, prTitle, prBody string) (Scope, []Change, error) {
	scope := Scope{Repo: opt.Repo, Since: opt.Since, PR: opt.PR}
	if opt.Head == "" {
		opt.Head = "HEAD"
	}
	head, err := gitx.ResolveSHA(opt.Cwd, opt.Head)
	if err != nil {
		return scope, nil, fmt.Errorf("resolve head (fetch both revisions): %w", err)
	}
	scope.Head = head
	var revs []revision
	if opt.PR > 0 {
		base, err := gitx.ResolveSHA(opt.Cwd, opt.Since)
		if err != nil {
			return scope, nil, fmt.Errorf("resolve PR base: %w", err)
		}
		scope.Base, err = gitx.MergeBase(opt.Cwd, base, head)
		if err != nil {
			return scope, nil, fmt.Errorf("resolve PR merge base (fetch full history): %w", err)
		}
		revs = []revision{{head, scope.Base, prTitle, prBody}}
	} else {
		revs, err = revisions(opt, &scope)
		if err != nil {
			return scope, nil, err
		}
	}
	changes := make([]Change, 0, len(revs))
	edits := make([][]fileEdit, 0, len(revs))
	var manifests changefacts.Manifests
	for _, rev := range revs {
		ch, files, err := inspectRevision(opt.Cwd, rev, opt.PR, &manifests)
		if err != nil {
			return scope, nil, err
		}
		changes = append(changes, ch)
		edits = append(edits, files)
	}
	if opt.PR == 0 {
		excludeReverts(revs, changes, edits)
	}
	return scope, changes, nil
}

type fileEdit struct {
	path, before, after string
}

// Pair newest first. A revert of a revert cancels the revert, restoring the
// original. Commit prose alone is never evidence of an inverse change.
func excludeReverts(revs []revision, changes []Change, edits [][]fileEdit) {
	bySHA := map[string]int{}
	for i, r := range revs {
		bySHA[r.sha] = i
	}
	for i, r := range revs {
		if changes[i].Excluded != "" || changes[i].Truncated {
			continue
		}
		match := revertTarget.FindAllStringSubmatch(r.body, 2)
		if len(match) != 1 {
			continue
		}
		j, ok := bySHA[match[0][1]]
		if !ok || j <= i || changes[j].Excluded != "" || changes[j].Truncated || !inverse(edits[i], edits[j]) {
			continue
		}
		changes[i].Excluded = "revert"
		changes[j].Excluded = "reverted"
		changes[j].RevertedBy = r.sha
	}
}

func inverse(a, b []fileEdit) bool {
	if len(a) == 0 || len(a) != len(b) {
		return false
	}
	for i, f := range a {
		if f.path != b[i].path || f.before != b[i].after || f.after != b[i].before {
			return false
		}
	}
	return true
}

// Keep memory bounded even when the history contains huge commit messages,
// generated code, or vendored files. Never retain a partial history.
func boundedHistory(cwd string, args ...string) (string, error) {
	var out boundedOutput
	cmd := exec.Command("git", args...)
	cmd.Dir, cmd.Stdout = cwd, &out
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("read release history with git %s: %w", args[0], err)
	}
	if out.truncated {
		return "", fmt.Errorf("release history metadata exceeds 4 MiB")
	}
	return out.buf.String(), nil
}

type boundedOutput struct {
	buf       bytes.Buffer
	truncated bool
}

func (b *boundedOutput) Write(p []byte) (int, error) {
	n := min(len(p), (4<<20)-b.buf.Len())
	if n < len(p) {
		b.truncated = true
	}
	b.buf.Write(p[:n])
	return len(p), nil
}

func inspectRevision(cwd string, r revision, pr int, manifests *changefacts.Manifests) (Change, []fileEdit, error) {
	ch := parseMessage(r, pr)
	args := []string{
		"-c", "core.quotePath=false", "diff-tree", "--root", "--no-commit-id",
		"--no-abbrev", "--patch-with-raw", "-r", "-z", "--no-renames", "--no-color",
		"--no-textconv", "--no-ext-diff", "--src-prefix=a/", "--dst-prefix=b/", "-U0",
	}
	if r.parent != "" {
		args = append(args, r.parent)
	}
	args = append(args, r.sha, "--")
	var out boundedOutput
	cmd := exec.Command("git", args...)
	cmd.Dir, cmd.Stdout = cwd, &out
	if err := cmd.Run(); err != nil {
		return ch, nil, fmt.Errorf("read release diff for %.12s: %w", r.sha, err)
	}
	ch.Truncated = out.truncated
	if out.buf.Len() == 0 {
		ch.Excluded = "empty"
		return ch, nil, nil
	}
	inventory, patch, ok := strings.Cut(out.buf.String(), "\x00\x00")
	if !ok {
		return ch, nil, fmt.Errorf("release file inventory too large or malformed for %.12s", r.sha)
	}
	fields := strings.Split(inventory, "\x00")
	if len(fields)%2 != 0 {
		return ch, nil, fmt.Errorf("invalid paths for %.12s", r.sha)
	}
	var files []fileEdit
	for len(fields) > 0 {
		parts := strings.Fields(fields[0])
		if len(parts) != 5 {
			return ch, nil, fmt.Errorf("invalid object IDs for %.12s", r.sha)
		}
		files = append(files, fileEdit{strings.Clone(fields[1]), strings.TrimPrefix(parts[0], ":") + parts[2], parts[1] + parts[3]})
		fields = fields[2:]
		if len(files) == 256 && len(fields) > 0 {
			ch.Truncated = true
			break
		}
	}
	// Discard any partial patch file before drawing conclusions.
	if out.truncated {
		last := strings.LastIndex(patch, "\ndiff --git ")
		patch = patch[:max(0, last)]
	}
	// A squash may change the commit ID. Bind edits to the exact changed
	// paths, modes and before/after blobs across both comparisons.
	if !ch.Truncated {
		ch.delta = fmt.Sprintf("%x", sha256.Sum256([]byte(inventory)))
	}
	detect(&ch, r, files, patch, cwd, pr > 0, manifests)
	return ch, files, nil
}
