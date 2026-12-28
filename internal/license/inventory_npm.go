package license

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"path"
	"regexp"
	"sort"
	"strings"

	"golang.org/x/mod/semver"
)

// Keep registry URLs out of the report. A digest of a lock entry still
// detects a repack, a registry change or changed license metadata.
type npmPackage struct {
	Name                 string
	Integrity            string
	Resolved             string
	Version              string
	License              json.RawMessage
	Dependencies         map[string]string
	DevDependencies      map[string]string
	OptionalDependencies map[string]string
	PeerDependencies     map[string]string
	Link                 bool
}

func (p npmPackage) requires(dev bool) map[string]string {
	result := map[string]string{}
	for _, m := range []map[string]string{p.PeerDependencies, p.Dependencies, p.OptionalDependencies} {
		for name, spec := range m {
			result[name] = spec
		}
	}
	if dev {
		for name, spec := range p.DevDependencies {
			result[name] = spec
		}
	}
	return result
}

func sortedNames[T any](packages map[string]T) []string {
	out := make([]string, 0, len(packages))
	for name := range packages {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

var npmName = regexp.MustCompile(`^(@[A-Za-z0-9_~-][A-Za-z0-9_.~-]*/)?[A-Za-z0-9_~-][A-Za-z0-9_.~-]*$`)

func validPackage(name string) bool {
	return len(name) <= 214 && npmName.MatchString(name)
}

func installName(location string) string {
	if len(location) > 2048 || !strings.HasPrefix(location, "node_modules/") {
		return ""
	}
	parts := strings.Split(strings.TrimPrefix(location, "node_modules/"), "/node_modules/")
	for _, part := range parts {
		if !validPackage(part) {
			return ""
		}
	}
	return parts[len(parts)-1]
}

func npmID(raw json.RawMessage) string {
	var id string
	if json.Unmarshal(raw, &id) != nil || !idPattern.MatchString(id) || strings.HasPrefix(id, "SEE LICENSE IN ") {
		return ""
	}
	return id
}

func (s *scan) readPackage(file string) (npmPackage, error) {
	var p npmPackage
	data, err := s.read(file, 1<<20)
	if err != nil {
		return p, err
	}
	if json.Unmarshal(data, &p) != nil || !strings.HasPrefix(strings.TrimSpace(string(data)), "{") {
		return p, errors.New("invalid package.json")
	}
	return p, nil
}

func (s *scan) npmLock(file string) error {
	data, err := s.read(file, maxManifest)
	if err != nil {
		return err
	}
	var lock struct {
		LockfileVersion int
		Packages        map[string]json.RawMessage
	}
	if json.Unmarshal(data, &lock) != nil {
		return errors.New("invalid package-lock.json")
	}
	manifest := path.Join(path.Dir(file), "package.json")
	if lock.LockfileVersion < 2 || lock.LockfileVersion > 3 || lock.Packages == nil {
		s.Gaps = append(s.Gaps, file+": expected npm lockfile v2 or v3 with packages")
		if s.files[manifest] {
			return s.npmFallback(manifest)
		}
		return nil
	}
	if len(lock.Packages) > maxDependencies+1 {
		return fmt.Errorf("more than %d lock entries", maxDependencies)
	}
	pkgs := map[string]npmPackage{}
	for k, v := range lock.Packages {
		var p npmPackage
		if json.Unmarshal(v, &p) != nil || string(v) == "null" {
			return errors.New("invalid npm lock entry")
		}
		pkgs[k] = p
	}
	direct := pkgs[""].requires(true)
	if s.files[manifest] {
		root, err := s.readPackage(manifest)
		if err != nil {
			return err
		}
		declared := root.requires(true)
		if _, ok := pkgs[""]; ok && !maps.Equal(declared, direct) {
			s.Gaps = append(s.Gaps, manifest+": dependency declarations differ from package-lock.json")
		}
		maps.Copy(direct, declared)
	}
	delete(pkgs, "")
	locations := sortedNames(pkgs)
	parents := map[string]string{}
	missing := 0
	edges := 0
	for _, parent := range locations {
		name := installName(parent)
		if name == "" {
			continue
		}
		for child := range pkgs[parent].requires(false) {
			edges++
			if edges > 100000 {
				return errors.New("npm dependency edge limit exceeded")
			}
			if !validPackage(child) {
				missing++
				continue
			}
			for dir := parent; ; dir = parentInstall(dir) {
				dest := path.Join(dir, "node_modules", child)
				if _, ok := pkgs[dest]; ok {
					if parents[dest] == "" {
						parents[dest] = name
					}
					break
				}
				if dir == "" {
					_, required := pkgs[parent].Dependencies[child]
					_, optional := pkgs[parent].OptionalDependencies[child]
					if required && !optional {
						missing++
					}
					break
				}
			}
		}
	}
	if missing > 0 {
		s.Gaps = append(s.Gaps, fmt.Sprintf("%s: %d unresolved transitive dependencies", file, missing))
	}
	for _, loc := range locations {
		p := pkgs[loc]
		name := installName(loc)
		if name == "" {
			s.Gaps = append(s.Gaps, file+": unsupported workspace or invalid package location")
			continue
		}
		d := Dependency{Ecosystem: "npm", Path: path.Join(path.Dir(file), loc), Manifest: file, Name: name, Version: p.Version, License: npmID(p.License)}
		// Ignore whitespace and field ordering when comparing lock entries.
		entry, err := json.Marshal(p)
		if err != nil {
			return errors.New("invalid npm lock metadata")
		}
		d.resolution = sha256.Sum256(entry)
		if d.License != "" {
			d.Source = file
		}
		if _, ok := direct[name]; ok && loc == "node_modules/"+name {
			d.Direct = true
			delete(direct, name)
		} else {
			d.Via = parents[loc]
		}
		if p.Name != "" && validPackage(p.Name) {
			d.Name = p.Name
		}
		if p.Link || len(d.Version) > 200 || !semver.IsValid("v"+d.Version) {
			d.Version = ""
			d.Issue = "Linked or unversioned package, inspect its local manifest"
		} else if p.Name != "" && !validPackage(p.Name) {
			d.Issue = "Invalid package name in lock entry"
		} else if s.blobs == nil {
			s.installed(&d)
		}
		if err := s.add(d); err != nil {
			return err
		}
	}
	if len(direct) > 0 {
		s.Gaps = append(s.Gaps, fmt.Sprintf("%s: %d declared packages missing from lock", file, len(direct)))
	}
	return nil
}

func parentInstall(dir string) string {
	start := strings.LastIndex(dir, "/node_modules/")
	if start < 0 {
		return ""
	}
	return dir[:start]
}

func (s *scan) installed(d *Dependency) {
	file := path.Join(d.Path, "package.json")
	p, err := s.readPackage(file)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		// A lockfile may be the only available evidence in a clean CI checkout.
	case err != nil || p.Version != d.Version || (p.Name != "" && p.Name != d.Name):
		d.Issue = "Installed package metadata does not match the lock entry"
		return
	default:
		id := npmID(p.License)
		if id != "" && d.License != "" && id != d.License {
			d.Issue = "Installed license identifier conflicts with lock entry"
			return
		}
		if id != "" {
			d.License = id
			d.Source = file
		}
	}
	s.evidence(d, s.root, d.Path, "")
}

// Without a lockfile, follow only declared edges in the local install tree.
// Retain the gap even if every declaration appears installed: no lock entry
// proves resolution or permits comparison to the same package at the base.
func (s *scan) npmFallback(file string) error {
	root, err := s.readPackage(file)
	if err != nil {
		return err
	}
	requires := root.requires(true)
	if len(requires) == 0 {
		return nil
	}
	s.Gaps = append(s.Gaps, file+": no usable npm lockfile, installed graph may be incomplete")
	if s.blobs != nil {
		return nil
	}
	type edge struct{ name, from, via string }
	queue := []edge{}
	for _, name := range sortedNames(requires) {
		queue = append(queue, edge{name: name})
	}
	seen := map[string]bool{}
	for i := 0; i < len(queue); i++ {
		if len(queue) > 100000 {
			return errors.New("npm dependency edge limit exceeded")
		}
		e := queue[i]
		if !validPackage(e.name) {
			return errors.New("invalid npm dependency name")
		}
		d := Dependency{Name: e.name, Manifest: file, Ecosystem: "npm", Direct: e.from == "", Via: e.via}
		var loc string
		var p npmPackage
		for dir := e.from; ; dir = parentInstall(dir) {
			loc = path.Join(dir, "node_modules", e.name)
			if len(loc) > 2048 {
				return errors.New("installed package nesting too deep")
			}
			d.Path = path.Join(path.Dir(file), loc)
			if seen[loc] {
				break
			}
			p, err = s.readPackage(path.Join(d.Path, "package.json"))
			if !errors.Is(err, fs.ErrNotExist) || dir == "" {
				break
			}
		}
		if seen[loc] {
			continue
		}
		seen[loc] = true
		if err != nil || len(p.Version) > 200 || !semver.IsValid("v"+p.Version) || p.Name != "" && p.Name != e.name {
			d.Issue = "Missing or invalid installed package, supply an npm v2 or v3 lockfile"
		} else {
			d.Version = p.Version
			d.License = npmID(p.License)
			if d.License != "" {
				d.Source = path.Join(d.Path, "package.json")
			}
			s.evidence(&d, s.root, d.Path, "")
			for _, name := range sortedNames(p.requires(false)) {
				queue = append(queue, edge{name: name, from: loc, via: e.name})
			}
		}
		if err := s.add(d); err != nil {
			return err
		}
	}
	return nil
}
