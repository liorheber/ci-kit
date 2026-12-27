package prove

import (
	"archive/tar"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/liorheber/ci-kit/internal/gitx"
)

// Extract regular files only. No checkout, submodule fetches or working tree edits.
func snapshot(ctx context.Context, cwd, sha, root string) error {
	if err := os.Mkdir(root, 0700); err != nil {
		return err
	}
	cmd := exec.CommandContext(ctx, "git", "archive", "--format=tar", sha)
	cmd.Dir = cwd
	pipe, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err = cmd.Start(); err != nil {
		return err
	}
	defer func() {
		pipe.Close()
		if cmd.ProcessState == nil {
			cmd.Process.Kill()
			cmd.Wait()
		}
	}()
	reader := tar.NewReader(pipe)
	var size int64
	for n := 0; ; n++ {
		h, err := reader.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return fmt.Errorf("read snapshot: %w", err)
		}
		if h.Typeflag != tar.TypeReg {
			continue
		}
		size += h.Size
		if size > 512<<20 || n > 100000 {
			return fmt.Errorf("snapshot exceeds 512 MiB or 100000 entries")
		}
		if !filepath.IsLocal(h.Name) {
			return fmt.Errorf("unsafe archive path %q", h.Name)
		}
		path := filepath.Join(root, h.Name)
		if err = os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			return err
		}
		file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600|h.FileInfo().Mode()&0100)
		if err != nil {
			return err
		}
		_, err = io.Copy(file, reader)
		closeErr := file.Close()
		if err != nil {
			return err
		}
		if closeErr != nil {
			return closeErr
		}
	}
	if _, err = io.Copy(io.Discard, pipe); err != nil {
		return err
	}
	return cmd.Wait()
}

func changed(cwd, base, head string) ([]string, error) {
	data, err := gitx.Run(cwd, "diff", "--no-ext-diff", "--no-textconv", "--no-renames", "--name-only", "-z", base, head, "--")
	if err != nil {
		return nil, err
	}
	files := []string{}
	for _, path := range strings.Split(data, "\x00") {
		if _, ok := language(path); !ok {
			continue
		}
		name := filepath.Base(path)
		if strings.HasSuffix(name, ".java") && (strings.Contains("/"+path, "/src/test/") || strings.HasSuffix(name, "Test.java") || strings.HasSuffix(name, "Tests.java") || name == "package-info.java" || name == "module-info.java") {
			continue
		}
		if strings.HasSuffix(name, "_test.go") || strings.HasPrefix(name, "test_") || strings.HasSuffix(name, "_test.py") || strings.Contains(name, ".test.") || strings.Contains(name, ".spec.") || strings.Contains("/"+path, "/vendor/") || strings.Contains("/"+path, "/node_modules/") {
			continue
		}
		files = append(files, path)
	}
	return files, nil
}

var header = regexp.MustCompile(`(?m)^@@ -([0-9]+)(,[0-9]+)? \+([0-9]+)(,[0-9]+)? @@`)

// Edit locates a single zero-context Git hunk. With a zero count,
// start is the line before the insertion point, as in a unified diff.
type Edit struct {
	Path      string `json:"path"`
	BaseStart int    `json:"base_start"`
	BaseCount int    `json:"base_count"`
	HeadStart int    `json:"head_start"`
	HeadCount int    `json:"head_count"`
}

func fileEdits(cwd, base, head, path string) ([]Edit, error) {
	diff, err := gitx.Run(cwd, "--literal-pathspecs", "diff", "--no-color", "--no-ext-diff", "--no-textconv", "--unified=0", base, head, "--", path)
	if err != nil {
		return nil, err
	}
	var edits []Edit
	for _, h := range header.FindAllStringSubmatch(diff, 50001) {
		if len(edits) >= 50000 {
			return nil, fmt.Errorf("too many edit hunks")
		}
		count := func(s string) int {
			if s == "" {
				return 1
			}
			n, _ := strconv.Atoi(s[1:])
			return n
		}
		before, _ := strconv.Atoi(h[1])
		after, _ := strconv.Atoi(h[3])
		edits = append(edits, Edit{path, before, count(h[2]), after, count(h[4])})
	}
	return edits, nil
}

func editedLines(edits []Edit) ([2][]int, []int, error) {
	var anchors []int
	var lines [2][]int
	for _, edit := range edits {
		for side := range lines {
			start, count := edit.BaseStart, edit.BaseCount
			if side == 1 {
				start, count = edit.HeadStart, edit.HeadCount
			}
			if side == 0 && count == 0 && start > 0 {
				// A pure insertion has no edited base lines. The adjacent old lines
				// can still identify an existing function with visible test examples.
				anchors = append(anchors, start, start+1)
			}
			if len(lines[side])+count > 50000 || len(anchors) > 100000 {
				return lines, nil, fmt.Errorf("too many changed lines")
			}
			for j := 0; j < count; j++ {
				lines[side] = append(lines[side], start+j)
			}
		}
	}
	return lines, anchors, nil
}
