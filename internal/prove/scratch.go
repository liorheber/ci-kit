package prove

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
)

// Detect writes in trusted host snapshots. This is for repeatability,
// never a security boundary. Sandbox sources are mounted read-only.
type scratchKey struct{}
type scratch struct {
	ctx    context.Context
	cwd    string
	trees  [2]scratchTree
	failed bool
}
type scratchFile struct {
	fs.FileInfo
	stamp stamp
}
type scratchTree struct {
	root, parent, sha string
	files             map[string]scratchFile
}

func withScratch(ctx context.Context, cwd string, roots, refs [2]string) (context.Context, error) {
	s := &scratch{ctx: ctx, cwd: cwd}
	for i, root := range roots {
		parent, err := filepath.EvalSymlinks(filepath.Dir(root))
		if err != nil {
			return ctx, err
		}
		s.trees[i] = scratchTree{root: root, parent: parent, sha: refs[i]}
		if err := s.trees[i].index(ctx); err != nil {
			return ctx, err
		}
	}
	return context.WithValue(ctx, scratchKey{}, s), nil
}

// Disregard only our own transient Go and Java probe files. Each
// compiler updates its own tree before any calls on that side.
func compiledIn(ctx context.Context, root, dir string) {
	s, _ := ctx.Value(scratchKey{}).(*scratch)
	if s == nil {
		return
	}
	for i := range s.trees {
		t := &s.trees[i]
		if root != t.root {
			continue
		}
		info, err := os.Lstat(dir)
		old, ok := t.files[dir]
		if err == nil && ok && info.IsDir() && os.SameFile(old.FileInfo, info) && old.Mode() == info.Mode() {
			t.files[dir] = scratchFile{FileInfo: info}
		}
	}
}

func (t *scratchTree) index(ctx context.Context) error {
	t.files = make(map[string]scratchFile)
	return filepath.WalkDir(t.root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		file := scratchFile{FileInfo: info}
		if !info.IsDir() {
			file.stamp, err = fileStamp(path, info)
		}
		t.files[path] = file
		return err
	})
}

var errModified = errors.New("snapshot modified")

func (t *scratchTree) reset(ctx context.Context, cwd string) (bool, error) {
	// In GOPATH mode even the parent can be inside a writable tree.
	if parent, err := filepath.EvalSymlinks(filepath.Dir(t.root)); err != nil || parent != t.parent {
		return false, errors.New("snapshot parent changed")
	}
	seen := 0
	changed := false
	err := filepath.WalkDir(t.root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		old, ok := t.files[path]
		if !ok {
			// Remove creations without following links or rebuilding large trees.
			changed = true
			if err := os.RemoveAll(path); err != nil {
				return err
			}
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		// A later input can remove a file created earlier in this batch.
		if info.IsDir() && !old.ModTime().Equal(info.ModTime()) {
			changed = true
		}
		if !os.SameFile(old.FileInfo, info) || old.Mode() != info.Mode() || (!info.IsDir() && (old.Size() != info.Size() || !old.ModTime().Equal(info.ModTime()))) {
			return errModified
		}
		if !info.IsDir() {
			stamp, err := fileStamp(path, info)
			if err != nil {
				return err
			}
			if stamp != old.stamp {
				return errModified
			}
		}
		seen++
		return nil
	})
	if err == nil && seen == len(t.files) {
		if changed {
			return true, t.index(ctx)
		}
		return false, nil
	}
	if ctx.Err() != nil {
		return false, ctx.Err()
	}
	// Deletions, replacements and changed tracked files need a fresh archive.
	if err := os.RemoveAll(t.root); err != nil {
		return false, err
	}
	if err := snapshot(ctx, cwd, t.sha, t.root); err != nil {
		return false, err
	}
	return true, t.index(ctx)
}

// Both workers have stopped. Use the enclosing run's deadline so an expired
// recovery or tracing budget cannot leak a dirty checkout into another call.
func resetScratch(ctx context.Context) (bool, error) {
	s, _ := ctx.Value(scratchKey{}).(*scratch)
	if s == nil {
		return false, nil
	}
	dirty := false
	for i := range s.trees {
		changed, err := s.trees[i].reset(s.ctx, s.cwd)
		if err != nil {
			s.failed = true
			return false, err
		}
		dirty = dirty || changed
	}
	return dirty, nil
}

const batchWrite = "batch_snapshot_write"

func pairAttempt(ctx context.Context, roots [2]string, t Target, inputs []Input) ([2][]Outcome, string, bool) {
	s, _ := ctx.Value(scratchKey{}).(*scratch)
	if s != nil && s.failed {
		return [2][]Outcome{}, "snapshot_reset_failed", false
	}
	out, reason, exited := executePair(ctx, roots, t, inputs)
	dirty, err := resetScratch(ctx)
	if err != nil {
		return [2][]Outcome{}, "snapshot_reset_failed", false
	}
	// A single input includes its explicit setup and follow-up steps.
	if dirty && len(inputs) > 1 && reason == "" {
		return [2][]Outcome{}, batchWrite, false
	}
	return out, reason, exited
}
