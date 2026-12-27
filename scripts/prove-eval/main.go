// Command prove-eval is a custodian-side scorer. It deliberately has no
// dependency on the subject under test or on any corpus or project code.
package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"time"
)

type entry struct {
	ID      string `json:"id"`
	Source  string `json:"source"`
	Control *bool  `json:"control"`
}

func loadIndex(data []byte, pin string) ([]entry, error) {
	digest := sha256.Sum256(data)
	if hex.EncodeToString(digest[:]) != pin {
		return nil, errors.New("index checksum mismatch")
	}
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	var rows []entry
	ids := map[string]bool{}
	for {
		var row entry
		err := d.Decode(&row)
		if err == io.EOF {
			break
		}
		if err != nil || row.ID == "" || ids[row.ID] || row.Control == nil || (*row.Control && row.Source != "Control") || (!*row.Control && row.Source != "BugsInPy" && row.Source != "BugsJS" && row.Source != "Go") {
			return nil, errors.New("invalid index or duplicate case")
		}
		ids[row.ID] = true
		rows = append(rows, row)
	}
	if len(rows) == 0 {
		return nil, errors.New("empty index")
	}
	return rows, nil
}

type request struct {
	Task    string   `json:"task"`
	ID      string   `json:"id"`
	Argv    []string `json:"argv,omitempty"`
	Witness *change  `json:"witness,omitempty"`
}
type response struct {
	Base     string `json:"base"`
	Head     string `json:"head"`
	BaseTest string `json:"base_test"`
	HeadTest string `json:"head_test"`
	Exit     *int   `json:"exit_code"`
	Report   report `json:"report"`
	Relevant bool   `json:"relevant"`
}
type runner func(context.Context, request) (response, error)

type cappedOutput struct {
	b bytes.Buffer
}

func (out *cappedOutput) Write(p []byte) (int, error) {
	if out.b.Len()+len(p) > 32<<20 {
		return 0, errors.New("response too large")
	}
	return out.b.Write(p)
}

// Only the trusted runner path comes from CLI arguments. Neither a replay
// string nor an index field is ever evaluated as a shell command.
func external(path string) runner {
	return func(ctx context.Context, req request) (response, error) {
		b, err := json.Marshal(req)
		if err != nil {
			return response{}, err
		}
		cmd := exec.CommandContext(ctx, path)
		cmd.WaitDelay = time.Second
		cmd.Stdin = bytes.NewReader(b)
		var out cappedOutput
		cmd.Stdout = &out
		// Do not publish logs, exceptions, filenames or runner output.
		if err = cmd.Run(); err != nil {
			return response{}, err
		}
		var r response
		err = decode(out.b.Bytes(), &r)
		return r, err
	}
}

func decode(b []byte, dest any) error {
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	if err := d.Decode(dest); err != nil {
		return err
	}
	if d.Decode(new(any)) != io.EOF {
		return errors.New("trailing data")
	}
	return nil
}

func main() {
	index := flag.String("index", "", "private JSONL case index")
	pin := flag.String("sha256", "", "previously frozen SHA-256 of the index")
	path := flag.String("isolated-runner", "", "absolute path to the custodian's trusted isolation driver")
	images := flag.String("images", "", "private JSON map for the Docker driver")
	imagePin := flag.String("images-sha256", "", "frozen SHA-256 of the private image map")
	flag.Parse()
	if flag.NArg() != 0 || (*path == "") == (*images == "") || (*path != "" && !filepath.IsAbs(*path)) || !regexp.MustCompile("^[a-f0-9]{64}$").MatchString(*pin) {
		fmt.Fprintln(os.Stderr, "supply --index, --sha256 and either an absolute --isolated-runner or --images and --images-sha256")
		os.Exit(2)
	}
	b, err := os.ReadFile(*index)
	if err != nil {
		fmt.Fprintln(os.Stderr, "could not read index")
		os.Exit(2)
	}
	rows, err := loadIndex(b, *pin)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	run := external(*path)
	if *images != "" {
		b, err = os.ReadFile(*images)
		if err != nil {
			fmt.Fprintln(os.Stderr, "could not read image map")
			os.Exit(2)
		}
		run, err = dockerRunner(rows, b, *imagePin)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(2)
		}
	}
	s := evaluate(rows, run)
	if *images != "" {
		s.ImagesSHA256 = *imagePin
	}
	s.IndexSHA256 = *pin
	if err = json.NewEncoder(os.Stdout).Encode(s); err != nil {
		os.Exit(2)
	}
	if !s.Pass {
		os.Exit(1)
	}
}
