package license

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// Read only conventional names, never arbitrary paths supplied by a package.
var licenseFile = regexp.MustCompile(`(?i)^(licen[cs]e|copying|notice)([.-](mit|isc|apache(-2[.]0)?|bsd(-[23]-clause)?|[al]?gpl(-[23][.]0)?))?([.](md|txt))?$`)
var possibleLicense = regexp.MustCompile(`(?i)^(licen[cs]e|copying|notice)[._-]`)

func isManifest(name string) bool {
	return name == "go.mod" || name == "go.work" || name == "package-lock.json" || name == "package.json"
}

func isEvidence(file string) bool {
	if !strings.Contains(file, "vendor/") && !strings.Contains(file, "node_modules/") {
		return false
	}
	name := path.Base(file)
	return name == "package.json" || licenseFile.MatchString(name) || possibleLicense.MatchString(name)
}

func (s *scan) gitList(args ...string) (string, error) {
	data, err := s.gitRead(16<<20, args...)
	return string(data), err
}

func (s *scan) gitRead(limit int, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", append([]string{"-c", "core.fsmonitor=false"}, args...)...)
	cmd.Dir = s.root
	cmd.Env = append(os.Environ(), "GIT_NO_LAZY_FETCH=1", "GIT_TERMINAL_PROMPT=0")
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err = cmd.Start(); err != nil {
		return nil, err
	}
	data, err := io.ReadAll(io.LimitReader(out, int64(limit)+1))
	if len(data) > limit || err != nil {
		cancel()
	}
	status := cmd.Wait()
	if err != nil {
		return nil, err
	}
	if len(data) > limit {
		return nil, fmt.Errorf("git %s output exceeds %d bytes, narrow the scan with --cwd", args[0], limit)
	}
	if status != nil {
		return nil, fmt.Errorf("git %s failed, check local history: %w", args[0], status)
	}
	return data, nil
}

func (s *scan) commitFiles() error {
	out, err := s.gitList("ls-tree", "-r", "-z", s.Base, "--", ".")
	if err != nil {
		return err
	}
	s.files = make(map[string]bool)
	s.blobs = make(map[string]string)
	for _, entry := range strings.Split(out, "\x00") {
		header, file, ok := strings.Cut(entry, "\t")
		if !ok || (!isManifest(path.Base(file)) && !isEvidence(file)) {
			continue
		}
		s.files[file] = true
		parts := strings.Fields(header)
		if len(parts) == 3 && (parts[0] == "100644" || parts[0] == "100755") {
			s.blobs[file] = parts[2]
		}
	}
	return nil
}

func (s *scan) read(file string, limit int) ([]byte, error) {
	if s.blobs == nil {
		return s.local(s.root, file, limit)
	}
	oid, ok := s.blobs[file]
	if !ok {
		return nil, errors.New("expected regular file in base")
	}
	if s.remaining < 0 {
		return nil, errors.New("license scan exceeded 64 MiB, narrow the scan with --cwd")
	}
	b, err := s.gitRead(limit, "cat-file", "blob", oid)
	s.remaining -= len(b)
	return b, err
}

// Inspect each component before opening. In particular, node_modules links
// and checked-in symlinks must never supply outside files to a provider.
func checkedPath(root, file string) (string, os.FileInfo, error) {
	if !fs.ValidPath(file) || !filepath.IsLocal(file) || strings.Contains(file, "\\") {
		return "", nil, errors.New("invalid relative file")
	}
	p := root
	var info os.FileInfo
	for _, part := range strings.Split(file, "/") {
		p = filepath.Join(p, part)
		var err error
		info, err = os.Lstat(p)
		if err != nil {
			return "", nil, err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return "", nil, errors.New("refusing symlink")
		}
	}
	return p, info, nil
}

func (s *scan) local(root, file string, limit int) ([]byte, error) {
	if s.remaining < 0 {
		return nil, errors.New("license scan exceeded 64 MiB, narrow the scan with --cwd")
	}
	p, info, err := checkedPath(root, file)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > int64(limit) {
		return nil, fmt.Errorf("expected regular file up to %d bytes", limit)
	}
	f, err := os.Open(p)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, int64(limit)+1))
	s.remaining -= len(b)
	if len(b) > limit || s.remaining < 0 {
		return nil, errors.New("license scan size limit exceeded")
	}
	return b, err
}

func safeText(body string) bool {
	return utf8.ValidString(body) && strings.IndexFunc(body, func(r rune) bool { return unicode.IsControl(r) && r != '\n' && r != '\r' && r != '\t' }) < 0
}

// Strip only a narrow attribution header. Retain unrecognized lines or
// apparent restrictions for manual review, even on a copyright line.
var attribution = regexp.MustCompile(`^Copyright (\(c\) )?([0-9]{4}(-([0-9]{4}|present))? )?[A-Za-z0-9][A-Za-z0-9.,' &-]{0,95}$`)
var restriction = regexp.MustCompile(`(?i)\b(no|not|only|use|except|commercial|exclude|prohibit|restrict|must|terms|subject|license|permitted|forbidden|limited|conditions|require|shall)\b`)

// Never treat the first line or a permissive-looking substring as proof.
// Fingerprint complete terms with whitespace folded, retaining all clauses.
// The MIT and Go BSD forms can start with a title and one copyright line.
func canonicalID(body string) string {
	lines := strings.Split(strings.TrimSpace(body), "\n")
	i := 0
	title := strings.TrimSpace(lines[i])
	if title == "MIT License" || title == "The MIT License (MIT)" || title == "BSD 3-Clause License" {
		i++
	}
	for i < len(lines) && strings.TrimSpace(lines[i]) == "" {
		i++
	}
	if i < len(lines) && attribution.MatchString(strings.TrimSpace(lines[i])) && !restriction.MatchString(lines[i]) {
		i++
	}
	sum := sha256.Sum256([]byte(strings.Join(strings.Fields(strings.Join(lines[i:], "\n")), " ")))
	switch fmt.Sprintf("%x", sum) {
	case "fe2a9817987f862eaced948f0468c7f51d2fedfc48c5c505b246a49a3870e9a5":
		if title != "BSD 3-Clause License" {
			return "MIT"
		}
	case "8ab6e442375769f45c2c6c374b82e352b44cf4cdc2dd19f3a65dca7383396f36":
		if !strings.Contains(title, "MIT") {
			return "BSD-3-Clause"
		}
	case "09ae9bf1886f530f7338889ef805f37b288ec6adedd1e1e32058921acf05a782":
		if i == 0 {
			return "Apache-2.0"
		}
	}
	return ""
}

var idPattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9.+():_ -]{0,255}$|^\([a-zA-Z0-9.+():_ -]{1,254}\)$`)

func evidenceFiles(root, dir string) ([]string, error) {
	p, info, err := checkedPath(root, dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil || !info.IsDir() {
		return nil, errors.New("linked or invalid package directory")
	}
	f, err := os.Open(p)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	names, err := f.Readdirnames(2049)
	if err != nil && err != io.EOF {
		return nil, err
	}
	if len(names) > 2048 {
		return nil, errors.New("too many files in package directory")
	}
	var evidence []string
	for _, name := range names {
		switch {
		case licenseFile.MatchString(name):
			evidence = append(evidence, name)
		case possibleLicense.MatchString(name):
			return nil, errors.New("additional license or notice file needs manual review")
		}
	}
	sort.Strings(evidence)
	return evidence, nil
}

func (s *scan) evidence(d *Dependency, root, dir, prefix string) {
	names, err := evidenceFiles(root, dir)
	if err != nil {
		d.Issue = "Check package directory for links, unsupported license filenames or inaccessible files"
		return
	}
	for _, name := range names {
		notice := strings.HasPrefix(strings.ToUpper(name), "NOTICE")
		if notice && d.Notice != "" || !notice && d.Text != "" {
			d.Issue = "Multiple license or notice files, review their combined terms"
			return
		}
		file := path.Join(dir, name)
		b, err := s.local(root, file, maxEvidence)
		if err != nil || !safeText(string(b)) || strings.TrimSpace(string(b)) == "" {
			d.Issue = "Unreadable, linked, empty, binary or oversized license evidence"
			return
		}
		if notice {
			d.Notice = string(b)
			continue
		}
		d.Source = path.Join(prefix, file)
		d.Text = string(b)
		id := canonicalID(d.Text)
		switch {
		case d.License == "":
			d.License = id
		case id != "" && d.License != id:
			d.Issue = "Declared license conflicts with local license text"
		case id == "":
			d.Unverified = d.License == "MIT" || d.License == "BSD-3-Clause" || d.License == "Apache-2.0"
		}
	}
	if d.Text == "" && d.License == "" {
		d.Issue = "No local license text or identifier found"
	}
}
