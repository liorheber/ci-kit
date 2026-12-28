package initcmd

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode"

	"github.com/liorheber/ci-kit/internal/config"
	"github.com/liorheber/ci-kit/internal/jevlint"
	"github.com/liorheber/ci-kit/internal/review"
)

type Options struct {
	Cwd                    string
	Force, DryRun, Offline bool
	CIDoctor, Remember, AI bool
	RetentionDays          int
}

type Result struct {
	OK             bool              `json:"ok"`
	Command        string            `json:"command"`
	DryRun         bool              `json:"dry_run"`
	Files          []File            `json:"files"`
	Wrote          []string          `json:"wrote"`
	Skipped        []string          `json:"skipped"`
	Presets        []string          `json:"presets,omitempty"`
	Detected       []string          `json:"detected,omitempty"`
	Suggestions    []Suggestion      `json:"suggestions,omitempty"`
	LocalProviders map[string]string `json:"local_providers,omitempty"`
}

type File struct {
	Path    string `json:"path"`
	Action  string `json:"action"`
	Preview string `json:"preview,omitempty"`
}

type Suggestion struct {
	Tool    string `json:"tool"`
	Reason  string `json:"reason"`
	Command string `json:"command,omitempty"`
}

func Run(opt Options) (Result, error) {
	if opt.Cwd == "" {
		opt.Cwd = "."
	}
	r := Result{OK: true, Command: "init", DryRun: opt.DryRun, Wrote: []string{}, Skipped: []string{}}
	if info, err := os.Stat(opt.Cwd); err != nil {
		return Result{}, err
	} else if !info.IsDir() {
		return Result{}, fmt.Errorf("expected a repository directory at %s", opt.Cwd)
	}
	if opt.Offline && (opt.CIDoctor || opt.AI) {
		return Result{}, errors.New("--offline is for PR setup and cannot be combined with --ai or --ci-doctor")
	}
	if opt.RetentionDays < 0 || opt.RetentionDays > 36500 || opt.RetentionDays != 0 && (!opt.CIDoctor || !opt.Remember) {
		return Result{}, errors.New("--retention-days requires --ci-doctor --remember and a value from 0 to 36500")
	}
	if opt.Remember && !opt.CIDoctor {
		return Result{}, errors.New("--remember requires --ci-doctor")
	}
	if opt.AI {
		r.LocalProviders = localProviders(opt.CIDoctor)
	}
	var existing string
	if opt.CIDoctor {
		if _, err := checkPath(opt.Cwd, doctorFile); err != nil {
			return Result{}, err
		}
		body, names, err := doctorWorkflow(opt)
		if err != nil {
			return Result{}, err
		}
		r.Detected = names
		r.Files = []File{{Path: doctorFile, Preview: body}}
	} else {
		r.Presets, r.Detected, r.Suggestions, existing = inspectRepo(opt.Cwd)
		// A new higher-priority file would silently mask a legacy policy.
		policy := config.DefaultPaths[0]
		for _, path := range config.DefaultPaths {
			if _, err := os.Lstat(filepath.Join(opt.Cwd, path)); err == nil {
				policy = path
				break
			} else if !os.IsNotExist(err) {
				return Result{}, err
			}
		}
		r.Files = []File{
			{Path: policy, Preview: config.ScaffoldYAML(r.Presets)},
			{Path: prFile, Preview: prWorkflow(opt.AI)},
		}
		if policy != config.DefaultPaths[0] {
			r.Files[0].Action = "keep"
		}
		if existing != "" && existing != prFile {
			r.Files[1].Path = existing
			r.Files[1].Action = "keep"
			r.Suggestions = append(r.Suggestions, Suggestion{Tool: "init", Reason: "Found ci-kit PR checks in " + existing + ". Merge any missing steps or model inputs there to avoid duplicate jobs."})
		}
	}

	// Plan all destinations before writing anything. Do not follow checkout
	// symlinks outside the repository, even for an explicit overwrite.
	for i := range r.Files {
		f := &r.Files[i]
		exists, err := checkPath(opt.Cwd, f.Path)
		if err != nil {
			return Result{}, err
		}
		switch {
		case f.Action == "keep":
			// Never create or overwrite an alternate workflow or policy path.
		case !exists:
			f.Action = "create"
		case opt.Force:
			f.Action = "replace"
		case f.Path == prFile:
			current, err := os.ReadFile(filepath.Join(opt.Cwd, prFile))
			if err != nil {
				return Result{}, err
			}
			f.Action = r.planPRUpdate(opt, strings.ReplaceAll(string(current), "\r\n", "\n"), existing)
		default:
			f.Action = "keep"
		}
		if f.Action == "keep" {
			if f.Path == doctorFile && (opt.AI || opt.Remember || opt.RetentionDays > 0) {
				r.Suggestions = append(r.Suggestions, Suggestion{"ci-doctor", "The existing watchdog was preserved. Review files[].preview before assuming model or memory settings changed.", ""})
			}
			r.Skipped = append(r.Skipped, f.Path)
		}
	}
	if opt.DryRun {
		return r, nil
	}
	for i := range r.Files {
		f := &r.Files[i]
		if f.Action != "keep" {
			full := filepath.Join(opt.Cwd, f.Path)
			if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
				return r, err
			}
			if err := os.WriteFile(full, []byte(f.Preview), 0o644); err != nil {
				return r, err
			}
			r.Wrote = append(r.Wrote, f.Path)
		}
		f.Preview = ""
	}
	return r, nil
}

func localProviders(doctor bool) map[string]string {
	providers := map[string]string{"advice": "", "scoring": ""}
	if !doctor {
		providers["lint"] = jevlint.AutoProvider()
	}
	for _, role := range []string{"advice", "scoring"} {
		if p := review.Select("auto", "", role == "scoring"); p != nil {
			providers[role] = p.Name
		}
	}
	return providers
}

// A mode switch can replace a stock template, never a customized workflow.
func (r *Result) planPRUpdate(opt Options, current, existing string) string {
	// Recognize only the exact templates of earlier releases. An explicit
	// mode change can upgrade those files, but plain init still leaves them alone.
	switch fmt.Sprintf("%x", sha256.Sum256([]byte(current))) {
	case "a1c0e6d6934f3984437c4fab67aa79fcb471ac20ec675c87742ae195790c218f",
		"db8a108b02acaf099a2df4d75340d947a82ae883fe0be7ffce39d8dcb05b63eb",
		"f1be5e7d5bfebf9e70d371e2fcea678b7896dd7681cbe06c51eee467f6adf39d",
		"2f8e819bbfad7684ac6c175e7a8c692a656a189aadc73877aed0fcbbf102f039":
		current = offlineWorkflow
	case "447c46344f7ee9b4c87c35272087e394b0ea456ebb62a33db1e63c978424959e",
		"e7bec86ca37e304d0525b0b8af1a66fa9de4d9d515bef926bac1af8fa4e40968",
		"a7f0617e89ca76555639034b0c0f93840dc135212789661359f4c0c94f39fe77",
		"b2043568de073a2d0022ff56ab8393f16c592c904c8c4f80d51b143e53ad8579":
		current = aiWorkflow
	}
	switch current {
	case offlineWorkflow:
		if opt.AI {
			return "replace"
		}
	case aiWorkflow:
		if opt.Offline {
			return "replace"
		}
		if !opt.AI {
			r.Suggestions = append(r.Suggestions, Suggestion{"init", "Your existing workflow still enables AI. Preview switching to offline checks.", "ci-kit init --offline --dry-run --json"})
		}
	default:
		if existing == "" {
			r.Suggestions = append(r.Suggestions, Suggestion{"init", prFile + " already exists and no ci-kit PR steps were detected. Compare the preview and merge the checks into an appropriate workflow.", "ci-kit init --dry-run --json"})
		} else if opt.AI || opt.Offline {
			r.Suggestions = append(r.Suggestions, Suggestion{"init", "Your custom workflow is unchanged. Compare its model inputs with files[].preview before assuming the requested mode is active.", ""})
		}
	}
	return "keep"
}

func checkPath(root, path string) (bool, error) {
	var exists bool
	for current := filepath.FromSlash(path); current != "."; current = filepath.Dir(current) {
		info, err := os.Lstat(filepath.Join(root, current))
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return false, err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return false, fmt.Errorf("refusing to follow symlink %s", current)
		}
		if current == filepath.FromSlash(path) {
			if !info.Mode().IsRegular() {
				return false, fmt.Errorf("expected a regular file at %s", current)
			}
			exists = true
		}
	}
	return exists, nil
}

func singleLine(value string) string {
	return strings.Join(strings.Fields(value), " ")
}

func Human(r Result) string {
	var b strings.Builder
	if r.DryRun {
		b.WriteString("ci-kit init (preview only)\n")
	} else {
		b.WriteString("ci-kit init\n")
	}
	if len(r.Presets) > 0 {
		fmt.Fprintln(&b, "  suggested presets", strings.Join(r.Presets, ", "))
	} else {
		fmt.Fprintln(&b, "  watch", singleLine(strings.Join(r.Detected, ", ")))
	}
	for _, f := range r.Files {
		verb := f.Action
		if !r.DryRun {
			verb = map[string]string{"create": "wrote", "replace": "replaced", "keep": "kept"}[verb]
		}
		fmt.Fprintln(&b, " ", verb, singleLine(f.Path))
	}
	if r.LocalProviders != nil {
		b.WriteString("  GitHub selects models at run time from the secrets passed to each step.\n")
		for _, role := range []string{"lint", "advice", "scoring"} {
			if provider, ok := r.LocalProviders[role]; ok {
				if provider == "" {
					provider = "no key"
				}
				fmt.Fprintf(&b, "  local %s: %s\n", role, provider)
			}
		}
	}
	for _, s := range r.Suggestions {
		fmt.Fprintf(&b, "  %s  %s\n", s.Tool, singleLine(s.Reason))
		if s.Command != "" {
			fmt.Fprintln(&b, "   ", s.Command)
		}
	}
	if r.DryRun && len(r.Files) == len(r.Skipped) {
		b.WriteString("No changes planned. Existing files will be kept.\n")
	} else if r.DryRun {
		b.WriteString("No files changed. Omit --dry-run to apply.\n")
	} else if len(r.Wrote) == 0 {
		b.WriteString("No files changed. Existing settings were preserved.\n")
	} else if r.Wrote[0] == doctorFile {
		b.WriteString("Review the workflow names and permissions, then commit on the default branch.\n")
	} else {
		b.WriteString("Review and commit the generated files, then open a pull request.\n")
	}
	return strings.Map(func(c rune) rune {
		if c != '\n' && unicode.IsControl(c) {
			return -1
		}
		return c
	}, b.String())
}
