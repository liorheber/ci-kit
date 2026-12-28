package license

import (
	"crypto/sha256"
	"errors"
	"os"
	"path"
	"path/filepath"

	"golang.org/x/mod/modfile"
	"golang.org/x/mod/module"
)

func moduleCache() string {
	if dir := os.Getenv("GOMODCACHE"); dir != "" {
		return dir
	}
	if list := filepath.SplitList(os.Getenv("GOPATH")); len(list) > 0 && list[0] != "" {
		return filepath.Join(list[0], "pkg", "mod")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, "go", "pkg", "mod")
}

// Read requirements, including explicit indirect ones. Do not run the Go
// toolchain on the target checkout or infer installed versions from go.sum.
func (s *scan) goModules(file string) error {
	b, err := s.read(file, maxManifest)
	if err != nil {
		return err
	}
	mod, err := modfile.Parse(file, b, nil)
	if err != nil {
		return errors.New("invalid go.mod, check module syntax")
	}
	cache := moduleCache()
	replacements := map[module.Version]module.Version{}
	for _, r := range mod.Replace {
		replacements[r.Old] = r.New
	}
	for _, r := range mod.Require {
		if module.Check(r.Mod.Path, r.Mod.Version) != nil {
			return errors.New("invalid module path or version")
		}
		d := Dependency{Ecosystem: "go", Name: r.Mod.Path, Version: r.Mod.Version, Path: r.Mod.Path, Manifest: file, Direct: !r.Indirect}
		if r.Indirect {
			d.Via = "go.mod // indirect"
		}
		repl, ok := replacements[r.Mod]
		if !ok {
			repl, ok = replacements[module.Version{Path: r.Mod.Path}]
		}
		if ok {
			d.resolution = sha256.Sum256([]byte(repl.String()))
			d.Issue = "Go replace directive, review the replacement module"
		} else if s.blobs == nil {
			vendor := path.Join(path.Dir(file), "vendor", d.Name)
			if _, err := os.Lstat(filepath.Join(s.root, vendor)); !errors.Is(err, os.ErrNotExist) {
				s.evidence(&d, s.root, vendor, "")
			} else if filepath.IsAbs(cache) {
				escaped, err := module.EscapePath(d.Name)
				if err != nil {
					return errors.New("invalid module path")
				}
				version, err := module.EscapeVersion(d.Version)
				if err != nil {
					return errors.New("invalid module version")
				}
				s.evidence(&d, cache, escaped+"@"+version, "$GOMODCACHE")
			} else {
				d.Issue = "Go module cache unavailable, vendor dependencies or set GOMODCACHE"
			}
		}
		if err := s.add(d); err != nil {
			return err
		}
	}
	return nil
}
