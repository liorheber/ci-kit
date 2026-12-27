package prove

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

type goLayoutKey struct{}
type goLayout struct {
	prefix     string
	workspaces map[string]string
}

// The prefix is used in both filesystem paths and copyable replay commands.
var goPrefix = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]*(/[A-Za-z0-9_][A-Za-z0-9_.-]*)*$`)

func validatePrefix(prefix string) error {
	if prefix != "" && (len(prefix) > 240 || !goPrefix.MatchString(prefix) || !filepath.IsLocal(prefix) || strings.HasSuffix(prefix, ".") || strings.Contains(prefix, "./")) {
		return errors.New("--go-import expects a canonical Go import path such as example.org/team/project")
	}
	return nil
}

// Give each revision a private GOPATH. This also isolates the recorded
// workload. No symlinks to a developer's workspace or module downloads.
func workspaceRoots(ctx context.Context, dir, prefix string) (context.Context, [3]string, error) {
	var roots [3]string
	// A legacy build resolves packages below GOPATH but locates its overlay
	// relative to the process working directory. Use the same physical path
	// for both, including systems where the temporary root is a symlink.
	if prefix != "" {
		physical, err := filepath.EvalSymlinks(dir)
		if err != nil {
			return ctx, roots, err
		}
		dir = physical
	}
	layout := goLayout{prefix: prefix, workspaces: map[string]string{}}
	for i, side := range []string{"base", "head", "recorder"} {
		work := filepath.Join(dir, side)
		roots[i] = work
		if prefix != "" {
			roots[i] = filepath.Join(work, "src", filepath.FromSlash(prefix))
			if err := os.MkdirAll(filepath.Dir(roots[i]), 0700); err != nil {
				return ctx, roots, err
			}
			layout.workspaces[roots[i]] = work
		}
	}
	if prefix != "" {
		ctx = context.WithValue(ctx, goLayoutKey{}, layout)
	}
	return ctx, roots, nil
}

func goWorkspace(ctx context.Context, dir string) string {
	layout, _ := ctx.Value(goLayoutKey{}).(goLayout)
	for root, work := range layout.workspaces {
		if rel, err := filepath.Rel(root, dir); err == nil && filepath.IsLocal(rel) {
			return work
		}
	}
	return ""
}

func mountPoint(ctx context.Context) string {
	if layout, ok := ctx.Value(goLayoutKey{}).(goLayout); ok {
		return "/gopath/src/" + layout.prefix
	}
	return "/src"
}
