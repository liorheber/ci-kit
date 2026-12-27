package prove

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var imageID = regexp.MustCompile("^sha256:[0-9a-f]{64}$")
var containerID = regexp.MustCompile("^[0-9a-f]{64}$")

type sandboxKey struct{}
type containers map[string]string

// Use one container per snapshot. Only the disposable regular files are
// visible to the guest. Build products never leave its private tmpfs.
func sandbox(ctx context.Context, roots [2]string, image string, budget time.Duration) (context.Context, func(), error) {
	return sandboxRoots(ctx, roots[:], image, budget)
}

func sandboxRoots(ctx context.Context, roots []string, image string, budget time.Duration) (context.Context, func(), error) {
	ids := containers{}
	cleanup := func() {
		for _, id := range ids {
			removeContainer(id)
		}
	}
	for _, root := range roots {
		if strings.ContainsAny(root, ",\n\r") {
			cleanup()
			return ctx, nil, errors.New("sandbox requires a simple temporary path")
		}
		// The parent directory remains private to our user. The guest UID must be
		// able to read the archive starting at the read-only mount point.
		err := filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				return os.Chmod(p, 0755)
			}
			if !d.Type().IsRegular() {
				return errors.New("unexpected special file in archive")
			}
			info, err := d.Info()
			if err != nil {
				return err
			}
			mode := os.FileMode(0644)
			if info.Mode()&0100 != 0 {
				mode = 0755
			}
			return os.Chmod(p, mode)
		})
		if err != nil {
			cleanup()
			return ctx, nil, err
		}
		out, err := exec.CommandContext(ctx, "docker", containerArgsAt(root, image, budget, mountPoint(ctx))...).Output()
		id := strings.TrimSpace(string(out))
		if err != nil || !containerID.MatchString(id) {
			cleanup()
			return ctx, nil, fmt.Errorf("could not start sandbox (check Docker and local image %s)", image)
		}
		ids[root] = id
	}
	return context.WithValue(ctx, sandboxKey{}, ids), cleanup, nil
}

func containerArgs(root, image string, budget time.Duration) []string {
	return containerArgsAt(root, image, budget, "/src")
}

func containerArgsAt(root, image string, budget time.Duration, mount string) []string {
	return []string{"run", "--detach", "--rm", "--pull=never", "--network=none", "--read-only", "--user=65532:65532", "--cap-drop=ALL",
		"--security-opt=no-new-privileges", "--cpus=2", "--memory=2g", "--pids-limit=128", "--log-driver=none",
		"--tmpfs=/tmp:rw,nosuid,nodev,exec,size=1024m,mode=1777",
		"--mount", "type=bind,source=" + root + ",target=" + mount + ",readonly",
		"--env=HOME=/tmp", "--env=TMPDIR=/tmp", "--env=TZ=UTC", "--env=GOCACHE=/tmp/go-cache", "--env=GOENV=off", "--env=GOTOOLCHAIN=local",
		"--env=GOPROXY=off", "--env=GOSUMDB=off", "--env=GOWORK=off", "--env=CGO_ENABLED=0",
		"--entrypoint=sleep", image, strconv.Itoa(int(budget.Seconds()) + 10)}
}

func removeContainer(id string) {
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	_ = exec.CommandContext(ctx, "docker", "rm", "--force", id).Run()
}

func guestBinary(path string) string { return "/tmp/" + filepath.Base(filepath.Dir(path)) + ".test" }

func (ids containers) command(dir, program string, args []string) (string, []string, error) {
	return ids.commandAt(dir, program, args, "/src")
}

func (ids containers) commandAt(dir, program string, args []string, mount string) (string, []string, error) {
	for root, id := range ids {
		rel, err := filepath.Rel(root, dir)
		if err != nil || !filepath.IsLocal(rel) {
			continue
		}
		workdir := mount
		if rel != "." {
			workdir += "/" + filepath.ToSlash(rel)
		}
		switch program {
		case "node", "python3", "java", "javac":
		case "go":
			args = append([]string(nil), args...)
			for i, arg := range args {
				if arg == "-o" && i+1 < len(args) {
					args[i+1] = guestBinary(args[i+1])
					break
				}
			}
		default:
			if !filepath.IsAbs(program) || filepath.Base(program) != "probe.test" {
				return "", nil, errors.New("unknown sandbox command")
			}
			program = guestBinary(program)
		}
		prefix := []string{"exec", "-i", "--workdir", workdir}
		if program == "go" && mount != "/src" {
			prefix = append(prefix, "--env=GO111MODULE=off", "--env=GOPATH=/gopath")
		}
		prefix = append(prefix, id, program)
		return id, append(prefix, args...), nil
	}
	return "", nil, errors.New("sandbox working directory outside snapshots")
}
