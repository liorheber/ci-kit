package gitx

import (
	"bytes"
	"fmt"
	"os/exec"
	"strings"
	"unicode"
)

func validateRef(ref string) error {
	if ref == "" {
		return fmt.Errorf("invalid git ref: empty ref")
	}
	if strings.HasPrefix(ref, "-") {
		return fmt.Errorf("invalid git ref %q: must not start with '-'", ref)
	}
	for _, r := range ref {
		if r == '\x00' {
			return fmt.Errorf("invalid git ref %q: must not contain NUL byte", ref)
		}
		if unicode.IsSpace(r) {
			return fmt.Errorf("invalid git ref %q: must not contain whitespace", ref)
		}
	}
	return nil
}

func isHexSHA(s string) bool {
	if len(s) != 40 && len(s) != 64 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
			return false
		}
	}
	return true
}

type Error struct {
	Args   []string
	Stderr string
	Err    error
}

func (e *Error) Error() string {
	msg := strings.TrimSpace(e.Stderr)
	if msg == "" && e.Err != nil {
		msg = e.Err.Error()
	}
	return fmt.Sprintf("git %s failed: %s", strings.Join(e.Args, " "), msg)
}

func Run(cwd string, args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	if cwd != "" {
		cmd.Dir = cwd
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return "", &Error{Args: args, Stderr: stderr.String(), Err: err}
	}
	return stdout.String(), nil
}

func ResolveSHA(cwd, ref string) (string, error) {
	if err := validateRef(ref); err != nil {
		return "", err
	}
	out, err := Run(cwd, "rev-parse", "--verify", "--end-of-options", ref+"^{commit}")
	if err != nil {
		return "", err
	}
	sha := strings.TrimSpace(out)
	if !isHexSHA(sha) {
		return "", fmt.Errorf("git rev-parse returned invalid SHA %q for ref %q", sha, ref)
	}
	return sha, nil
}

func MergeBase(cwd, base, head string) (string, error) {
	if err := validateRef(base); err != nil {
		return "", err
	}
	if err := validateRef(head); err != nil {
		return "", err
	}
	out, err := Run(cwd, "merge-base", "--end-of-options", base, head)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(out), nil
}

type FileStatus string

const (
	StatusAdded    FileStatus = "added"
	StatusModified FileStatus = "modified"
	StatusDeleted  FileStatus = "deleted"
	StatusRenamed  FileStatus = "renamed"
	StatusCopied   FileStatus = "copied"
	StatusUnknown  FileStatus = "unknown"
)

type ChangedFile struct {
	Path    string     `json:"path"`
	Status  FileStatus `json:"status"`
	OldPath string     `json:"old_path,omitempty"`
}

func mapStatus(code string) FileStatus {
	if code == "" {
		return StatusUnknown
	}
	switch code[0] {
	case 'A':
		return StatusAdded
	case 'M':
		return StatusModified
	case 'D':
		return StatusDeleted
	case 'R':
		return StatusRenamed
	case 'C':
		return StatusCopied
	default:
		return StatusUnknown
	}
}

var diffConfigArgs = []string{
	"-c", "diff.mnemonicPrefix=false",
	"-c", "diff.noprefix=false",
	"-c", "core.quotePath=false",
}

func runDiff(cwd string, args ...string) (string, error) {
	full := make([]string, 0, len(diffConfigArgs)+1+len(args))
	full = append(full, diffConfigArgs...)
	full = append(full, "diff")
	full = append(full, args...)
	return Run(cwd, full...)
}

func ListChangedFiles(cwd, base, head string) ([]ChangedFile, error) {
	if err := validateRef(base); err != nil {
		return nil, err
	}
	if err := validateRef(head); err != nil {
		return nil, err
	}
	out, err := runDiff(cwd, "--name-status", "-M", "--end-of-options", base+"..."+head, "--")
	if err != nil {
		// Fall back to two-dot if three-dot fails (unrelated histories).
		out, err = runDiff(cwd, "--name-status", "-M", "--end-of-options", base, head, "--")
		if err != nil {
			return nil, err
		}
	}
	var files []ChangedFile
	for _, line := range strings.Split(out, "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		parts := strings.Split(line, "\t")
		status := mapStatus(parts[0])
		if status == StatusRenamed || status == StatusCopied {
			oldPath, next := "", ""
			if len(parts) > 1 {
				oldPath = normalize(parts[1])
			}
			if len(parts) > 2 {
				next = normalize(parts[2])
			}
			files = append(files, ChangedFile{Path: next, Status: status, OldPath: oldPath})
			continue
		}
		path := ""
		if len(parts) > 1 {
			path = normalize(parts[1])
		}
		files = append(files, ChangedFile{Path: path, Status: status})
	}
	return files, nil
}

func UnifiedDiff(cwd, base, head string) (string, error) {
	if err := validateRef(base); err != nil {
		return "", err
	}
	if err := validateRef(head); err != nil {
		return "", err
	}
	out, err := runDiff(cwd, "--no-color", "--no-ext-diff", "-M", "--end-of-options", base+"..."+head, "--")
	if err != nil {
		out, err = runDiff(cwd, "--no-color", "--no-ext-diff", "-M", "--end-of-options", base, head, "--")
	}
	return out, err
}

func ShowFile(cwd, ref, filePath string) (string, error) {
	if err := validateRef(ref); err != nil {
		return "", err
	}
	// Without the final --, Git reads a missing app/[id]/file as a pattern and
	// prints nothing instead of failing.
	return Run(cwd, "show", "--end-of-options", ref+":"+filePath, "--")
}

type Commit struct {
	SHA     string `json:"sha"`
	Subject string `json:"subject"`
	Body    string `json:"body"`
	Author  string `json:"author"`
}

func ListCommits(cwd, base, head string) ([]Commit, error) {
	if err := validateRef(base); err != nil {
		return nil, err
	}
	if err := validateRef(head); err != nil {
		return nil, err
	}
	out, err := Run(cwd, "log", "--format=%H%x1f%s%x1f%b%x1f%an%x1e", "--end-of-options", base+".."+head, "--")
	if err != nil {
		return nil, err
	}
	var commits []Commit
	for _, chunk := range strings.Split(out, "\x1e") {
		chunk = strings.TrimSpace(chunk)
		if chunk == "" {
			continue
		}
		parts := strings.Split(chunk, "\x1f")
		c := Commit{}
		if len(parts) > 0 {
			c.SHA = parts[0]
		}
		if len(parts) > 1 {
			c.Subject = parts[1]
		}
		if len(parts) > 2 {
			c.Body = strings.TrimSpace(parts[2])
		}
		if len(parts) > 3 {
			c.Author = parts[3]
		}
		commits = append(commits, c)
	}
	return commits, nil
}

func CurrentBranch(cwd string) string {
	out, err := Run(cwd, "rev-parse", "--abbrev-ref", "HEAD")
	if err != nil {
		return "HEAD"
	}
	return strings.TrimSpace(out)
}

func normalize(p string) string {
	p = strings.ReplaceAll(p, "\\", "/")
	return strings.TrimPrefix(p, "./")
}
