package cli

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/liorheber/ci-kit/internal/exitcode"
)

// All paths, including the external sentinels, belong to disposable test
// directories. --trust allows the Python code to write on the host.
func TestProvePythonScratch(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 unavailable")
	}
	const module = `from pathlib import Path
root = Path(__file__).parent
label = root / 'assets' / 'nested' / 'label.txt'

def read():
    if (root / 'pending').exists():
        return 'leftover'
    return label.read_text()
`
	const readCall = `{"path":"stock.py","function":"read","args":[]}`
	run := func(t *testing.T, source, calls, function string, compared int, kind string) {
		t.Helper()
		dir := t.TempDir()
		initGitRepo(t, dir)
		const rel = "assets/nested/label.txt"
		for _, rev := range []string{"old", "new"} {
			write(t, dir, rel, rev)
			write(t, dir, "stock.py", source+"\nrevision = '"+rev+"'\n")
			git(t, dir, "add", "stock.py", rel)
			git(t, dir, "commit", "-m", rev)
		}
		// The caller's uncommitted state must neither supply nor receive data.
		write(t, dir, rel, "local")
		write(t, dir, "stock.py", "raise RuntimeError('workspace')\n")
		write(t, dir, "calls.jsonl", calls)
		flag := "--inputs"
		if kind == "chosen" {
			flag = "--chosen"
		}
		r := proveResult(t, dir, exitcode.Findings, "--base", "HEAD^", "--trust", flag, "calls.jsonl", "--recorded-only")
		if r.Compared != compared || r.Sources[kind] != compared || len(r.Skipped) != 0 || len(r.Changes) != 1 {
			t.Fatalf("unexpected comparisons: %+v", r)
		}
		c := r.Changes[0]
		if c.Function != function || c.Before.Kind != "return" || c.After.Kind != "return" || c.Before.Value != "old" || c.After.Value != "new" {
			t.Fatalf("did not read pristine revision data: %+v", c)
		}
		if !strings.HasPrefix(c.Replay, "ci-kit prove --trust ") || !strings.Contains(c.Replay, r.Base) || !strings.Contains(c.Replay, r.Head) {
			t.Fatal(c.Replay)
		}
		if err := os.Remove(filepath.Join(dir, "calls.jsonl")); err != nil {
			t.Fatal(err)
		}
		again := proveResult(t, dir, exitcode.Findings, strings.Fields(c.Replay)[2:]...)
		if again.Compared != 1 || len(again.Skipped) != 0 || len(again.Changes) != 1 || again.Sources["replay"] != 1 || again.Changes[0].Replay != c.Replay ||
			!reflect.DeepEqual(again.Changes[0].Before, c.Before) || !reflect.DeepEqual(again.Changes[0].After, c.After) ||
			!reflect.DeepEqual(again.Changes[0].Input.PriorArgs, c.Input.PriorArgs) {
			t.Fatalf("replay mismatch: %+v", again)
		}
		for path, want := range map[string]string{rel: "local", "stock.py": "raise RuntimeError('workspace')\n"} {
			if got, err := os.ReadFile(filepath.Join(dir, path)); err != nil || string(got) != want {
				t.Fatalf("caller file %q changed: %q %v", path, got, err)
			}
		}
		if _, err := os.Stat(filepath.Join(dir, "pending")); !os.IsNotExist(err) {
			t.Fatalf("caller received scratch files: %v", err)
		}
	}
	t.Run("independent targets", func(t *testing.T) {
		run(t, module+`
def prepare():
    label.write_text('bad')
    (root / 'pending').touch()
    return True
`, `{"path":"stock.py","function":"prepare","args":[]}
`+readCall, "read", 2, "recorded")
	})
	t.Run("independent chosen calls in one batch", func(t *testing.T) {
		run(t, module+`
def access(action):
    if action == 'reserve':
        label.write_text('bad')
        return True
    return read()
`, `{"path":"stock.py","function":"access","args":["reserve"]}
{"path":"stock.py","function":"access","args":["check"]}`, "access", 2, "chosen")
	})
	t.Run("source truncation during confirmation", func(t *testing.T) {
		run(t, module+`
def consume():
    opening = read()
    label.write_text('')
    Path(__file__).write_text('')
    return opening
`, `{"path":"stock.py","function":"consume","args":[]}`, "consume", 1, "recorded")
	})
	t.Run("nested directory replaced by symlink", func(t *testing.T) {
		other := t.TempDir()
		if err := os.Symlink(other, filepath.Join(t.TempDir(), "probe")); err != nil {
			t.Skipf("directory symlinks unavailable: %v", err)
		}
		write(t, other, "label.txt", "untouched")
		write(t, other, "notes", "untracked")
		t.Cleanup(func() {
			for name, want := range map[string]string{"label.txt": "untouched", "notes": "untracked"} {
				if got, err := os.ReadFile(filepath.Join(other, name)); err != nil || string(got) != want {
					t.Errorf("external %s changed: %q %v", name, got, err)
				}
			}
			if entries, err := os.ReadDir(other); err != nil || len(entries) != 2 {
				t.Errorf("reset wrote through symlink: %v %v", entries, err)
			}
		})
		run(t, module+fmt.Sprintf(`
def consume():
    folder = label.parent
    if folder.is_symlink():
        return 'leftover'
    opening = read()
    label.unlink()
    folder.rmdir()
    folder.symlink_to(%q, target_is_directory=True)
    return opening
`, other), `{"path":"stock.py","function":"consume","args":[]}`, "consume", 1, "recorded")
	})
	t.Run("explicit sequence", func(t *testing.T) {
		run(t, module+`
def stage(action):
    pending = root / 'pending'
    if action == 'save':
        pending.write_text(read())
        label.unlink()
        return True
    return pending.read_text()
`, `{"path":"stock.py","function":"stage","prior_args":[["save"]],"args":["load"]}`, "stage", 1, "recorded")
	})
}
