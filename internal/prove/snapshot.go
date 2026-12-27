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
		if strings.HasSuffix(name, "_test.go") || strings.HasPrefix(name, "test_") || strings.HasSuffix(name, "_test.py") || strings.Contains(name, ".test.") || strings.Contains(name, ".spec.") || strings.Contains("/"+path, "/vendor/") || strings.Contains("/"+path, "/node_modules/") {
			continue
		}
		files = append(files, path)
	}
	return files, nil
}

var header = regexp.MustCompile(`(?m)^@@ -([0-9]+)(,[0-9]+)? \+([0-9]+)(,[0-9]+)? @@`)

func editedLines(cwd, base, head, path string) ([2][]int, error) {
	var lines [2][]int
	diff, err := gitx.Run(cwd, "--literal-pathspecs", "diff", "--no-color", "--no-ext-diff", "--no-textconv", "--unified=0", base, head, "--", path)
	if err != nil {
		return lines, err
	}
	for _, h := range header.FindAllStringSubmatch(diff, -1) {
		for side := range lines {
			i := 1 + 2*side
			start, _ := strconv.Atoi(h[i])
			count := 1
			if h[i+1] != "" {
				count, _ = strconv.Atoi(h[i+1][1:])
			}
			if len(lines[side])+count > 50000 {
				return lines, fmt.Errorf("too many changed lines")
			}
			for j := 0; j < count; j++ {
				lines[side] = append(lines[side], start+j)
			}
		}
	}
	return lines, nil
}
