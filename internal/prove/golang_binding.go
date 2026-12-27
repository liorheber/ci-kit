package prove

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
)

var errGoDeclaration = errors.New("Go declaration unavailable")

func validGoTargetPath(path string) bool {
	return filepath.IsLocal(path) && filepath.ToSlash(filepath.Clean(path)) == path &&
		!strings.ContainsAny(path, "\\\x00\r\n") && strings.HasSuffix(path, ".go") && !strings.HasSuffix(path, "_test.go")
}

// A Go declaration is identified by its package and receiver-qualified
// name, not the filename. Allow a move only if the supplied path names the
// exact declaration on one side, and both package names and directories
// match. A gate must always anchor its call to the reviewed base file.
// Scope this resolution to a single pair. Standalone goRun remains strict.
func goPairTargets(ctx context.Context, roots [2]string, t Target, inputs []Input) ([2]Target, string) {
	bound := [2]Target{t, t}
	if !validGoTargetPath(t.Path) {
		return bound, failureReason(0, errGoDeclaration, "execution_failed")
	}
	dir := filepath.Dir(t.Path)
	var pkgName string
	for i, root := range roots {
		pkg, err := readGoPackage(ctx, filepath.Join(root, dir))
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				err = errGoDeclaration
			}
			return bound, failureReason(i, err, "execution_failed")
		}
		d := pkg.funcs[t.Name]
		if d == nil || d.fn == nil || goName(d.fn) != t.Name || pkg.name == "" || i == 1 && pkg.name != pkgName {
			return bound, failureReason(i, errGoDeclaration, "execution_failed")
		}
		pkgName = pkg.name
		path := filepath.ToSlash(filepath.Join(dir, d.path))
		if !validGoTargetPath(path) || filepath.Dir(path) != dir {
			return bound, failureReason(i, errGoDeclaration, "execution_failed")
		}
		bound[i].Path = path
	}
	if bound[0].Path != t.Path {
		if bound[1].Path != t.Path {
			return bound, failureReason(0, errGoDeclaration, "execution_failed")
		}
		for _, in := range inputs {
			if in.Source == "contract" {
				return bound, failureReason(0, errGoDeclaration, "execution_failed")
			}
		}
	}
	return bound, ""
}
