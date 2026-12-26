package gitx

import (
	"bytes"
	"fmt"
	"os/exec"
	"strings"
)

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
	out, err := Run(cwd, "rev-parse", ref)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(out), nil
}

func MergeBase(cwd, base, head string) (string, error) {
	out, err := Run(cwd, "merge-base", base, head)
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

func ListChangedFiles(cwd, base, head string) ([]ChangedFile, error) {
	out, err := Run(cwd, "diff", "--name-status", "-M", base+"..."+head)
	if err != nil {
		// Fall back to two-dot if three-dot fails (unrelated histories).
		out, err = Run(cwd, "diff", "--name-status", "-M", base, head)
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
	out, err := Run(cwd, "diff", "--no-color", "--no-ext-diff", "-M", base+"..."+head)
	if err != nil {
		out, err = Run(cwd, "diff", "--no-color", "--no-ext-diff", "-M", base, head)
	}
	return out, err
}

func ShowFile(cwd, ref, filePath string) (string, error) {
	return Run(cwd, "show", ref+":"+filePath)
}

type Commit struct {
	SHA     string `json:"sha"`
	Subject string `json:"subject"`
	Body    string `json:"body"`
	Author  string `json:"author"`
}

func ListCommits(cwd, base, head string) ([]Commit, error) {
	out, err := Run(cwd, "log", "--format=%H%x1f%s%x1f%b%x1f%an%x1e", base+".."+head)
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
