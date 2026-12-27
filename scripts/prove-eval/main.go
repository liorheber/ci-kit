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
	"strings"
	"time"
)

var goModulePath = regexp.MustCompile("^[a-zA-Z0-9_][a-zA-Z0-9_.-]*(/[a-zA-Z0-9_][a-zA-Z0-9_.-]*)*$")

type entry struct {
	Explore       bool   `json:"explore,omitempty"`
	GoImport      string `json:"go_import,omitempty"`
	ResolveJS     bool   `json:"resolve_js,omitempty"`
	ProposalCount *int   `json:"proposal_count,omitempty"`
	AIRounds      int    `json:"ai_rounds,omitempty"`
	FixedAt       string `json:"fixed_at,omitempty"`
	SelectionMS   *int64 `json:"selection_ms,omitempty"`
	ID            string `json:"id"`
	Source        string `json:"source"`
	Control       *bool  `json:"control"`
}

func (row entry) layout() []string {
	var flags []string
	if row.GoImport != "" {
		flags = append(flags, "--go-import", row.GoImport)
	}
	if row.ResolveJS {
		flags = append(flags, "--resolve-js")
	}
	return flags
}

func eligibleGoFix(stamp string, now time.Time) bool {
	date, err := time.Parse(time.RFC3339, stamp)
	cutoff := time.Date(2027, time.January, 1, 0, 0, 0, 0, time.UTC)
	return err == nil && !date.Before(cutoff) && !date.After(now)
}

func loadIndex(data []byte, pin string) ([]entry, error) {
	digest := sha256.Sum256(data)
	if hex.EncodeToString(digest[:]) != pin {
		return nil, errors.New("index checksum mismatch")
	}
	d := json.NewDecoder(bytes.NewReader(data))
	var rows []entry
	ids := map[string]bool{}
	for {
		var raw json.RawMessage
		err := d.Decode(&raw)
		if err == io.EOF {
			break
		}
		var row entry
		if err != nil || !uniqueFields(raw) || !strictDecode(raw, &row) || row.ID == "" || ids[row.ID] || row.Control == nil || (*row.Control && row.Source != "Control") || (!*row.Control && row.Source != "BugsInPy" && row.Source != "BugsJS" && row.Source != "Go") {
			return nil, errors.New("invalid index or duplicate case")
		}
		if path := row.GoImport; path != "" && (len(path) > 240 || !goModulePath.MatchString(path) || strings.HasSuffix(path, ".") || strings.Contains(path, "./")) {
			return nil, errors.New("invalid frozen Go import path")
		}
		if row.Source == "Go" && !eligibleGoFix(row.FixedAt, time.Now()) {
			return nil, errors.New("Go fixes require a verified fixed_at timestamp after December 2026 and no later than the evaluation")
		}
		if row.SelectionMS != nil && *row.SelectionMS < 1 {
			return nil, errors.New("selection_ms must be positive")
		}
		if row.AIRounds < 0 || row.AIRounds > 3 || row.AIRounds != 0 && row.SelectionMS == nil {
			return nil, errors.New("model replay requires 1–3 ai_rounds and positive selection_ms")
		}
		if row.ProposalCount != nil && (*row.ProposalCount < 0 || row.SelectionMS == nil || row.AIRounds != 0) {
			return nil, errors.New("proposal_count requires a nonnegative count, positive selection_ms and no model replay")
		}
		if len(rows) > 0 && (row.Explore != rows[0].Explore || (row.ProposalCount == nil) != (rows[0].ProposalCount == nil) || (row.SelectionMS == nil) != (rows[0].SelectionMS == nil) || row.AIRounds != rows[0].AIRounds) {
			return nil, errors.New("use a single input policy for all cases")
		}
		ids[row.ID] = true
		rows = append(rows, row)
	}
	if len(rows) == 0 {
		return nil, errors.New("empty index")
	}
	return rows, nil
}

// encoding/json accepts duplicate fields and case-insensitive aliases.
// Private protocol objects must have one unambiguous interpretation.
// Do not fold the keys of user-provided dictionaries inside calls.
func uniqueFields(data []byte) bool {
	d := json.NewDecoder(bytes.NewReader(data))
	if tok, err := d.Token(); err != nil || tok != json.Delim('{') {
		return false
	}
	seen := map[string]bool{}
	for d.More() {
		tok, err := d.Token()
		name, ok := tok.(string)
		var raw json.RawMessage
		if err != nil || !ok || name != strings.ToLower(name) || seen[name] || d.Decode(&raw) != nil {
			return false
		}
		seen[name] = true
	}
	_, err := d.Token()
	return err == nil && d.Decode(new(any)) == io.EOF
}

func strictDecode(data []byte, dest any) bool {
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	return d.Decode(dest) == nil && d.Decode(new(any)) == io.EOF
}

func oracleResponse(task string, data []byte) (response, error) {
	if uniqueFields(data) {
		switch task {
		case "verify":
			var v struct {
				Base     string `json:"base"`
				Head     string `json:"head"`
				BaseTest string `json:"base_test"`
				HeadTest string `json:"head_test"`
			}
			if strictDecode(data, &v) && v.BaseTest != "" && v.HeadTest != "" {
				return response{Base: v.Base, Head: v.Head, BaseTest: v.BaseTest, HeadTest: v.HeadTest}, nil
			}
		case "judge":
			var j struct {
				Relevant *bool `json:"relevant"`
			}
			if strictDecode(data, &j) && j.Relevant != nil {
				return response{Relevant: *j.Relevant}, nil
			}
		}
	}
	return response{}, errors.New("invalid oracle response")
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
		if req.Task != "run" {
			return oracleResponse(req.Task, out.b.Bytes())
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
