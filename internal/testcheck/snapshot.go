package testcheck

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/liorheber/ci-kit/internal/gitx"
)

// repository describes the checkout. Nothing here writes to it.
type repository struct {
	root, prefix, objects, shallow, format string
	keyEnv                                 string   // the policy's own name for a model key
	changed                                []string // paths outside tests that the change touched
}

func openRepository(cwd string) (repository, error) {
	var r repository
	out, err := gitx.Run(cwd, "rev-parse", "--show-toplevel")
	if err != nil {
		return r, err
	}
	if r.root, err = filepath.EvalSymlinks(strings.TrimRight(out, "\r\n")); err != nil {
		return r, err
	}
	if out, err = gitx.Run(cwd, "rev-parse", "--show-prefix"); err != nil {
		return r, err
	}
	r.prefix = strings.TrimRight(out, "\r\n")
	for name, target := range map[string]*string{"objects": &r.objects, "shallow": &r.shallow} {
		if out, err = gitx.Run(cwd, "rev-parse", "--git-path", name); err != nil {
			return r, err
		}
		p := strings.TrimRight(out, "\r\n")
		if !filepath.IsAbs(p) {
			p = filepath.Join(cwd, p)
		}
		if p, err = filepath.Abs(p); err != nil {
			return r, err
		}
		*target = p
	}
	r.format = "sha1"
	if out, err = gitx.Run(cwd, "rev-parse", "--show-object-format"); err == nil {
		r.format = strings.TrimSpace(out)
	}
	return r, nil
}

var gitError = regexp.MustCompile(`(?m)^error: .*$`)

// additions is what the change added to the Python code.
type additions struct {
	names        map[string][]string            // by file
	members      map[string]map[string][]string // by file and class
	added, tests []string
}

type snapshot struct {
	root, sha string
	repo      repository
	temp      string        // where this side's tests write temporary files
	limit     time.Duration // for one command, or 0
	fresh     *additions    // set on the old side
}

func (s snapshot) git(ctx context.Context, args ...string) error {
	full := append([]string{"-c", "core.hooksPath=" + os.DevNull, "-c", "advice.detachedHead=false", "-c", "core.fsmonitor=false",
		// Git LFS files stay pointers. A missing git-lfs must not stop the check.
		"-c", "filter.lfs.smudge=", "-c", "filter.lfs.clean=", "-c", "filter.lfs.process=", "-c", "filter.lfs.required=false",
		"-c", "user.name=ci-kit", "-c", "user.email=ci-kit@localhost", "-c", "commit.gpgSign=false", "--literal-pathspecs"}, args...)
	r := execute(ctx, s.root, environment(s, "GIT_TERMINAL_PROMPT=0"), "git", full...)
	switch {
	case r.err != nil:
		return r.err
	case r.timedOut:
		return context.DeadlineExceeded
	case r.code != 0:
		return fmt.Errorf("git %s: %s", args[0], firstLines(string(r.stderr), 2))
	}
	// Git exits 0 when a checkout cannot read some of its files.
	if m := gitError.FindString(string(r.stderr)); m != "" {
		return fmt.Errorf("git %s: %s. A partial clone does not have every file. Use a full clone, without --filter", args[0], m)
	}
	return nil
}

// newSnapshot checks a revision out in a separate repository that borrows the
// original objects. Tests that call Git keep working and no worktree, index,
// ref or hook in the checkout changes.
func newSnapshot(ctx context.Context, repo repository, sha, root string) (snapshot, error) {
	s := snapshot{root: root, sha: sha, repo: repo, temp: root + "-tmp"}
	for _, dir := range []string{root, s.temp} {
		if err := os.Mkdir(dir, 0o700); err != nil {
			return s, err
		}
	}
	if err := s.git(ctx, "init", "--quiet", "--template=", "--object-format="+repo.format, "."); err != nil {
		return s, err
	}
	if err := os.MkdirAll(filepath.Join(root, ".git/objects/info"), 0o700); err != nil {
		return s, err
	}
	if err := os.WriteFile(filepath.Join(root, ".git/objects/info/alternates"), []byte(filepath.ToSlash(repo.objects)+"\n"), 0o600); err != nil {
		return s, err
	}
	if raw, err := os.ReadFile(repo.shallow); err == nil {
		if err := os.WriteFile(filepath.Join(root, ".git/shallow"), raw, 0o600); err != nil {
			return s, err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return s, err
	}
	// Version tests call git describe.
	if _, err := os.Stat(filepath.Join(root, ".git/reftable")); err != nil {
		if tags, err := gitx.Run(repo.root, "for-each-ref", "--format=%(objectname) %(refname)", "refs/tags"); err == nil && tags != "" {
			if err := os.WriteFile(filepath.Join(root, ".git/packed-refs"), []byte(tags), 0o600); err != nil {
				return s, err
			}
		}
	}
	return s, s.git(ctx, "checkout", "--quiet", "--detach", sha)
}

// settle commits the copied tests, so a test that needs a clean tree has one.
func (s snapshot) settle(ctx context.Context) error {
	if err := s.git(ctx, "add", "--update"); err != nil {
		return err
	}
	return s.git(ctx, "commit", "--quiet", "--no-verify", "--allow-empty", "-m", "Tests from the change")
}

// take gives the listed paths the content they have in another revision.
// A path missing there is removed. An empty list is a no-op, since Git would
// otherwise switch the whole snapshot.
func (s snapshot) take(ctx context.Context, sha string, paths []string) error {
	keep, exists := []string{}, map[string]bool{}
	for rest := paths; len(rest) > 0; rest = rest[min(len(rest), 200):] {
		args := append([]string{"--literal-pathspecs", "ls-tree", "-r", "-z", "--name-only", "--full-tree", sha, "--"}, rest[:min(len(rest), 200)]...)
		out, err := gitx.Run(s.root, args...)
		if err != nil {
			return err
		}
		for _, p := range strings.Split(out, "\x00") {
			exists[p] = true
		}
	}
	for _, p := range paths {
		if !filepath.IsLocal(filepath.FromSlash(p)) {
			return fmt.Errorf("unsafe path %q", p)
		}
		if exists[p] {
			keep = append(keep, p)
		} else if err := os.RemoveAll(filepath.Join(s.root, filepath.FromSlash(p))); err != nil {
			return err
		}
	}
	for len(keep) > 0 {
		n := min(len(keep), 200)
		if err := s.git(ctx, append([]string{"checkout", "--quiet", sha, "--"}, keep[:n]...)...); err != nil {
			return err
		}
		keep = keep[n:]
	}
	return nil
}

// Caches written during a run must stay in the snapshot.
var moduleCaches = map[string]bool{".cache": true, ".vite": true, ".vite-temp": true, ".vitest": true, ".vitest-attachments": true}

// linkModules lends installed npm packages to a snapshot. A workspace package
// is a link to source in the checkout, so it is pointed at the snapshot's copy.
// Otherwise the old revision would import the new code and seem to pass.
func (s snapshot) linkModules() error {
	out, err := gitx.Run(s.root, "ls-tree", "-r", "--name-only", "-z", s.sha)
	if err != nil {
		return err
	}
	dirs := map[string]bool{".": true}
	for _, p := range strings.Split(out, "\x00") {
		if path.Base(p) == "package.json" && !strings.Contains("/"+p, "/node_modules/") {
			dirs[path.Dir(p)] = true
		}
	}
	for dir := range dirs {
		from := filepath.Join(s.repo.root, filepath.FromSlash(dir), "node_modules")
		to := filepath.Join(s.root, filepath.FromSlash(dir), "node_modules")
		if _, err := os.Lstat(to); err == nil {
			continue // tracked in Git
		}
		if err := s.linkPackages(from, to, true); err != nil {
			return err
		}
	}
	return nil
}

func (s snapshot) linkPackages(from, to string, top bool) error {
	entries, err := os.ReadDir(from)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := os.MkdirAll(to, 0o700); err != nil {
		return err
	}
	for _, e := range entries {
		if moduleCaches[e.Name()] {
			continue
		}
		source, target := filepath.Join(from, e.Name()), filepath.Join(to, e.Name())
		if top && strings.HasPrefix(e.Name(), "@") && e.IsDir() {
			if err := s.linkPackages(source, target, false); err != nil {
				return err
			}
			continue
		}
		if real, err := filepath.EvalSymlinks(source); err == nil {
			if rel, ok := inside(s.repo.root, real); ok && !strings.Contains("/"+filepath.ToSlash(rel)+"/", "/node_modules/") {
				source = filepath.Join(s.root, rel)
			}
		}
		if err := os.Symlink(source, target); err != nil {
			return err
		}
	}
	return nil
}

// storeLink finds a package in pnpm's store that links to changed workspace
// source. Node resolves it inside the checkout, so the old side could load the
// new code. Rebuilding the store would mean copying every package in it.
func (s snapshot) storeLink(changed []string) string {
	store := filepath.Join(s.repo.root, "node_modules/.pnpm/*/node_modules")
	links, _ := filepath.Glob(filepath.Join(store, "*"))
	scoped, _ := filepath.Glob(filepath.Join(store, "@*/*"))
	for _, link := range append(links, scoped...) {
		to, err := os.Readlink(link)
		if err != nil {
			continue
		}
		if !filepath.IsAbs(to) {
			to = filepath.Join(filepath.Dir(link), to)
		}
		rel, ok := inside(s.repo.root, to)
		if !ok || strings.Contains("/"+filepath.ToSlash(rel)+"/", "/node_modules/") {
			continue
		}
		for _, p := range changed {
			if strings.HasPrefix(p, filepath.ToSlash(rel)+"/") {
				return filepath.ToSlash(rel)
			}
		}
	}
	return ""
}
