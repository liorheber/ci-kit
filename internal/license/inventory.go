package license

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"unicode"

	"github.com/liorheber/ci-kit/internal/gitx"
)

type Change struct {
	Kind            string `json:"kind"`
	PreviousVersion string `json:"previous_version,omitempty"`
	PreviousLicense string `json:"previous_license,omitempty"`
}

type Dependency struct {
	Change     *Change `json:"change,omitempty"`
	Ecosystem  string  `json:"ecosystem"`
	Name       string  `json:"name"`
	Version    string  `json:"version"`
	Manifest   string  `json:"manifest"`
	Path       string  `json:"path"`
	Direct     bool    `json:"direct"`
	Via        string  `json:"via,omitempty"`
	License    string  `json:"license,omitempty"`
	Source     string  `json:"source,omitempty"`
	Issue      string  `json:"issue,omitempty"`
	Unverified bool    `json:"unverified,omitempty"`
	Text       string  `json:"-"`
	Notice     string  `json:"-"`
	// A lock entry, not arbitrary installed state, determines the baseline.
	resolution [32]byte
}

type Inventory struct {
	Dependencies []Dependency `json:"dependencies"`
	Manifests    []string     `json:"manifests"`
	Gaps         []string     `json:"gaps"`
	Base         string       `json:"base,omitempty"`
	Total        int          `json:"total"`
}

type scan struct {
	Inventory
	root      string
	files     map[string]bool
	blobs     map[string]string
	remaining int
}

const (
	maxManifest     = 16 << 20
	maxEvidence     = 128 << 10
	maxDependencies = 5000
	maxManifests    = 256
	maxTotal        = 64 << 20
)

func Discover(cwd, base string) (Inventory, error) {
	root, err := filepath.Abs(cwd)
	if err != nil {
		return Inventory{}, err
	}
	root, err = filepath.EvalSymlinks(root)
	if err != nil {
		return Inventory{}, err
	}
	s := &scan{root: root, remaining: maxTotal}
	if err = s.workingFiles(); err != nil {
		return Inventory{}, err
	}
	if err = s.collect(); err != nil {
		return Inventory{}, err
	}
	s.Total = len(s.Dependencies)
	if base != "" {
		s.Base, err = gitx.ResolveSHA(root, base)
		if err != nil {
			return Inventory{}, fmt.Errorf("resolve license base: %w", err)
		}
		if err = s.compare(); err != nil {
			return Inventory{}, err
		}
	}
	sort.Strings(s.Gaps)
	return s.Inventory, nil
}

func (s *scan) collect() error {
	s.Dependencies = []Dependency{}
	s.Gaps = []string{}
	s.Manifests = []string{}
	for f := range s.files {
		if !isManifest(path.Base(f)) || ignoredDir(path.Dir(f)) {
			continue
		}
		if sensitive(f) || strings.IndexFunc(f, unicode.IsControl) >= 0 {
			return errors.New("unsafe manifest path")
		}
		if path.Base(f) == "go.work" {
			s.Gaps = append(s.Gaps, f+": check workspace overrides separately")
			continue
		}
		s.Manifests = append(s.Manifests, f)
	}
	sort.Strings(s.Manifests)
	if len(s.Manifests) > maxManifests {
		return fmt.Errorf("more than %d manifests, narrow the scan with --cwd", maxManifests)
	}
	for _, file := range s.Manifests {
		var err error
		switch path.Base(file) {
		case "go.mod":
			err = s.goModules(file)
		case "package-lock.json":
			err = s.npmLock(file)
		case "package.json":
			if !s.files[path.Join(path.Dir(file), "package-lock.json")] {
				err = s.npmFallback(file)
			}
		}
		if err != nil {
			return fmt.Errorf("%s: %w", file, err)
		}
	}
	if len(s.Manifests) == 0 {
		s.Gaps = append(s.Gaps, "No go.mod, package.json or package-lock.json found. Check --cwd and supported ecosystems.")
	}
	return nil
}

// Match declarations from the exact base snapshot. A moving cache or a fresh
// npm install is not a license change. Committed license text changes are.
func (s *scan) compare() error {
	old := &scan{root: s.root, remaining: maxTotal, Inventory: Inventory{Base: s.Base}}
	if err := old.commitFiles(); err != nil {
		return err
	}
	if err := old.collect(); err != nil {
		return fmt.Errorf("license base: %w", err)
	}
	type key struct{ manifest, location string }
	previous := make(map[key]Dependency)
	for _, d := range old.Dependencies {
		previous[key{d.Manifest, d.Path}] = d
	}
	changed := s.changedEvidence(old)
	if s.remaining < 0 || old.remaining < 0 {
		return errors.New("license comparison exceeded 64 MiB, narrow the scan with --cwd")
	}
	selected := []Dependency{}
	for _, d := range s.Dependencies {
		prev, ok := previous[key{d.Manifest, d.Path}]
		dir := d.Path
		if d.Ecosystem == "go" {
			dir = path.Join(path.Dir(d.Manifest), "vendor", d.Path)
		}
		change := &Change{PreviousVersion: prev.Version, PreviousLicense: prev.License}
		switch {
		case !ok:
			change.Kind = "added"
		case prev.Name != d.Name:
			change.Kind = "replaced"
		case prev.Version != d.Version:
			change.Kind = "version"
		case changed[dir]:
			change.Kind = "evidence"
		case d.Direct != prev.Direct || d.resolution != prev.resolution:
			change.Kind = "metadata"
		default:
			continue
		}
		d.Change = change
		selected = append(selected, d)
	}
	s.Dependencies = selected
	return nil
}

func (s *scan) changedEvidence(old *scan) map[string]bool {
	changed := map[string]bool{}
	for file := range s.files {
		if !isEvidence(file) {
			continue
		}
		dir := path.Dir(file)
		if changed[dir] {
			continue
		}
		if !old.files[file] {
			changed[dir] = true
			continue
		}
		limit := maxEvidence
		if path.Base(file) == "package.json" {
			limit = 1 << 20
		}
		a, err := s.read(file, limit)
		if err != nil {
			changed[dir] = true
			continue
		}
		b, err := old.read(file, limit)
		if err != nil || !bytes.Equal(a, b) {
			changed[dir] = true
		}
	}
	for file := range old.files {
		if !s.files[file] && isEvidence(file) {
			changed[path.Dir(file)] = true
		}
	}
	return changed
}

func (s *scan) add(d Dependency) error {
	if sensitive(d.Name) || sensitive(d.Version) || sensitive(d.License) || sensitive(d.Path) || sensitive(d.Via) {
		return errors.New("sensitive dependency metadata withheld")
	}
	if len(s.Dependencies) >= maxDependencies {
		return fmt.Errorf("more than %d dependencies, narrow the scan with --cwd", maxDependencies)
	}
	if s.remaining < 0 {
		return errors.New("license scan exceeded 64 MiB, narrow the scan with --cwd")
	}
	s.Dependencies = append(s.Dependencies, d)
	return nil
}

func ignoredDir(dir string) bool {
	for _, part := range strings.Split(dir, "/") {
		switch part {
		case ".git", "node_modules", "vendor", "dist", ".next", "coverage":
			return true
		}
	}
	return false
}

func (s *scan) workingFiles() error {
	s.files = make(map[string]bool)
	_, err := gitx.Run(s.root, "rev-parse", "--show-toplevel")
	if err != nil {
		return filepath.WalkDir(s.root, func(file string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				if file != s.root && ignoredDir(d.Name()) {
					return filepath.SkipDir
				}
			} else if isManifest(d.Name()) {
				rel, err := filepath.Rel(s.root, file)
				if err != nil {
					return err
				}
				s.files[filepath.ToSlash(rel)] = true
				if len(s.files) > maxManifests {
					return fmt.Errorf("more than %d manifests, narrow the scan with --cwd", maxManifests)
				}
			}
			return nil
		})
	}
	out, err := s.gitList("ls-files", "-z", "--cached", "--others", "--exclude-standard")
	if err != nil {
		return err
	}
	for _, file := range strings.Split(out, "\x00") {
		if !isManifest(path.Base(file)) && !isEvidence(file) {
			continue
		}
		// A tracked manifest can have been deleted in the working tree.
		if _, err := os.Lstat(filepath.Join(s.root, file)); !errors.Is(err, os.ErrNotExist) {
			s.files[file] = true
		}
	}
	return nil
}
