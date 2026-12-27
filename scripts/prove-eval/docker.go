package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os/exec"
	"regexp"
	"time"
)

type pair struct {
	Public string `json:"public"`
	Oracle string `json:"oracle"`
}

// Build these images independently of the product. The two images do not
// share a directory, history, environment, network or running container.
func dockerRunner(rows []entry, data []byte, pin string) (runner, error) {
	invalid := errors.New("invalid or unpinned image map")
	sum := sha256.Sum256(data)
	var images map[string]pair
	if hex.EncodeToString(sum[:]) != pin || decode(data, &images) != nil || len(rows) != len(images) {
		return nil, invalid
	}
	id := regexp.MustCompile("^sha256:[a-f0-9]{64}$")
	public := map[string]bool{}
	for _, row := range rows {
		p := images[row.ID]
		if !id.MatchString(p.Public) || !id.MatchString(p.Oracle) {
			return nil, invalid
		}
		public[p.Public] = true
	}
	for _, p := range images {
		if public[p.Oracle] {
			return nil, invalid
		}
	}
	return func(ctx context.Context, q request) (response, error) {
		args, input, err := containerArgs(images[q.ID], q)
		if err != nil {
			return response{}, err
		}
		cmd := exec.CommandContext(ctx, "docker", args...)
		cmd.WaitDelay = time.Second
		cmd.Stdin = bytes.NewReader(input)
		var out cappedOutput
		cmd.Stdout = &out
		code := 0
		if err := cmd.Run(); err != nil {
			var exit *exec.ExitError
			if !errors.As(err, &exit) || q.Task != "run" || (exit.ExitCode() != 1 && exit.ExitCode() != 2) {
				return response{}, err
			}
			code = exit.ExitCode()
		}
		var r response
		if q.Task == "run" {
			r.Exit = &code
			// A product error is a miss. Never pass stderr to the judge.
			if code == 2 && out.b.Len() == 0 {
				return r, nil
			}
			err = decode(out.b.Bytes(), &r.Report)
		} else {
			err = decode(out.b.Bytes(), &r)
		}
		return r, err
	}, nil
}

func containerArgs(p pair, q request) ([]string, []byte, error) {
	args := []string{"run", "--rm", "-i", "--pull=never", "--network=none", "--read-only", "--cap-drop=ALL", "--security-opt=no-new-privileges", "--user=65532:65532", "--pids-limit=256", "--memory=2g", "--cpus=2", "--tmpfs=/tmp:rw,exec,nosuid,nodev,size=1g", "--env=HOME=/tmp", "--workdir=/repo", "--entrypoint=/usr/bin/timeout"}
	switch q.Task {
	case "run":
		// The scorer builds argv itself and checks replay tokens. Pass only
		// the arguments, never user-specified shell text or the case ID.
		if len(q.Argv) >= 2 && q.Argv[0] == "ci-kit" && q.Argv[1] == "prove" {
			args = append(args, p.Public, "-k", "2", "115", "/opt/ci-kit")
			return append(args, q.Argv[1:]...), nil, nil
		}
	case "verify":
		return append(args, p.Oracle, "-k", "2", "580", "/opt/verify"), nil, nil
	case "judge":
		b, err := json.Marshal(q.Witness)
		return append(args, p.Oracle, "-k", "2", "115", "/opt/judge"), b, err
	}
	return nil, nil, errors.New("unknown task")
}
