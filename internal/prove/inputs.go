package prove

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"
)

func readLocal(cwd, path string) ([]byte, error) {
	if !filepath.IsAbs(path) {
		path = filepath.Join(cwd, path)
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, (8<<20)+1))
	if len(b) > 8<<20 {
		return nil, errors.New("file exceeds 8 MiB")
	}
	return b, err
}

func loadCases(o Options) ([]Case, error) {
	if o.Proposals == "" {
		return reviewedCases(o)
	}
	if o.Replay != "" || o.Sequence {
		return nil, errors.New("--proposals cannot be combined with --replay or --sequence")
	}
	var cases []Case
	if o.Inputs != "" || o.Chosen != "" {
		reviewed, err := reviewedCases(o)
		if err != nil {
			return nil, err
		}
		cases = reviewed
	}
	data, err := readLocal(o.Cwd, o.Proposals)
	if err != nil {
		return nil, fmt.Errorf("proposed calls: %w", err)
	}
	start := len(cases)
	for line := 1; len(data) > 0; line++ {
		var raw []byte
		raw, data, _ = bytes.Cut(data, []byte{'\n'})
		raw = bytes.TrimSpace(raw)
		if len(raw) == 0 {
			continue
		}
		// Proposals have the same input restrictions as provider calls.
		// In particular, they cannot request setup or override provenance.
		c, ok := aiCall(string(raw))
		if !ok {
			return nil, fmt.Errorf("proposal line %d: expected a non-sensitive JSON call with path, function, args and optional Python kwargs (4 KiB maximum)", line)
		}
		c.Source = "proposed"
		cases = append(cases, c)
	}
	if len(cases) == start {
		return nil, errors.New("expected at least one proposed call")
	}
	return cases, nil
}

func reviewedCases(o Options) ([]Case, error) {
	if o.Chosen == "" {
		return readCases(o, "recorded")
	}
	if o.Replay != "" {
		return nil, errors.New("choose either --replay or --chosen")
	}
	var cases []Case
	if o.Inputs != "" {
		var err error
		cases, err = readCases(o, "recorded")
		if err != nil {
			return nil, err
		}
	}
	o.Inputs = o.Chosen
	selected, err := readCases(o, "chosen")
	if err != nil {
		return nil, fmt.Errorf("chosen calls: %w", err)
	}
	return append(cases, selected...), nil
}

func readCases(o Options, source string) ([]Case, error) {
	var cases []Case
	var b []byte
	var err error
	if o.Replay != "" {
		if o.Inputs != "" {
			return nil, errors.New("choose either --replay or --inputs")
		}
		b, err = base64.RawURLEncoding.DecodeString(o.Replay)
		if err != nil || len(b) > 32768 {
			return nil, errors.New("invalid replay data")
		}
	} else if o.Inputs != "" {
		b, err = readLocal(o.Cwd, o.Inputs)
		if err != nil {
			return nil, err
		}
	} else if o.RecordedOnly && o.Record == "" && o.Gate == "" {
		return nil, errors.New("--recorded-only requires --inputs, --chosen, --proposals or --record")
	} else {
		return nil, nil
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	dec.DisallowUnknownFields()
	for {
		var c Case
		err = dec.Decode(&c)
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("case %d: invalid JSON object: %w", len(cases)+1, err)
		}
		c.Source = source
		if o.Replay != "" {
			c.Source = "replay"
		}
		if err = c.validate(); err != nil {
			return nil, fmt.Errorf("case %d: %w", len(cases)+1, err)
		}
		cases = append(cases, c)
	}
	if len(cases) == 0 || o.Replay != "" && len(cases) != 1 {
		return nil, errors.New("expected at least one input or exactly one replay")
	}
	return cases, nil
}

func replay(base, head string, t Target, in Input) string {
	in.Source = ""
	token := base64.RawURLEncoding.EncodeToString([]byte(encode(Case{t.Path, t.Name, in})))
	return "ci-kit prove --trust --base " + base + " --head " + head + " --replay " + token
}

// Require the exact function name and a concrete result or argument on the same line.
// A missing description is different from an unmentioned result.
func mention(description string, t Target, in Input, before, after Outcome) (*bool, string) {
	if description == "" {
		return nil, ""
	}
	matched := false
	values := append([]any{before.Value, after.Value}, in.Args...)
	for key, value := range in.Kwargs {
		if !strings.HasPrefix(key, "$") {
			values = append(values, value)
		}
	}
	terms := make([]string, 0, len(values))
	for _, v := range values {
		if str, ok := v.(string); ok {
			// Separators, indentation and Markdown bullets are not
			// evidence of a string argument unless explicitly quoted.
			if strings.IndexFunc(str, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsNumber(r) }) >= 0 {
				terms = append(terms, str)
			} else {
				terms = append(terms, encode(str))
				if !strings.ContainsAny(str, "'\\\r\n") {
					terms = append(terms, "'"+str+"'")
				}
			}
		} else if s := encode(v); s != "" {
			terms = append(terms, s)
		}
	}
	for description != "" {
		var line string
		line, description, _ = strings.Cut(description, "\n")
		at := wordIndex(line, t.Name)
		if at < 0 {
			continue
		}
		// The function name itself cannot also be the evidence for a
		// value. Preserve the original line for inspection.
		for _, s := range terms {
			if wordIndex(line[:at], s) >= 0 || wordIndex(line[at+len(t.Name):], s) >= 0 {
				matched = true
				return &matched, strings.TrimSpace(line)
			}
		}
	}
	return &matched, ""
}

// Match identifiers across supported languages. In particular an ASCII
// suffix of a Unicode identifier and the digits of a different decimal
// should never lower the review priority of a difference.
func wordIndex(line, word string) int {
	ident := func(r rune) bool {
		return r == '_' || r == '$' || unicode.IsLetter(r) || unicode.IsNumber(r) || unicode.IsMark(r)
	}
	digit := func(b byte) bool { return b >= '0' && b <= '9' }
	group := func(i int) bool {
		return i > 0 && i+3 < len(line) && line[i] == ',' && digit(line[i-1]) &&
			digit(line[i+1]) && digit(line[i+2]) && digit(line[i+3]) &&
			(i+4 == len(line) || !digit(line[i+4]))
	}
	for pos := 0; word != "" && pos < len(line); {
		i := strings.Index(line[pos:], word)
		if i < 0 {
			return -1
		}
		i += pos
		end := i + len(word)
		left, _ := utf8.DecodeLastRuneInString(line[:i])
		right, _ := utf8.DecodeRuneInString(line[end:])
		pos = i + 1
		if ident(right) || (ident(left) && !(left == '$' && digit(word[0]))) {
			continue
		}
		if digit(word[0]) && (left == '-' || left == '+' || left == '−' || left == '.' || group(i-1)) {
			continue
		}
		if digit(word[len(word)-1]) && (group(end) || right == '.' && end+1 < len(line) && digit(line[end+1])) {
			continue
		}
		return i
	}
	return -1
}

// Save only compared calls. The capture is deliberately opt-in and never
// replaces a corpus, even when the requested output path is a symlink.
func saveCases(cwd, path string, cases []Case) error {
	return writePrivateCalls(cwd, path, len(cases), func(i int) ([]byte, error) {
		c := cases[i]
		c.Source = ""
		return json.Marshal(c)
	})
}

func writePrivateCalls(cwd, path string, n int, line func(int) ([]byte, error)) error {
	if !filepath.IsAbs(path) {
		path = filepath.Join(cwd, path)
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	ok := false
	defer func() {
		if !ok {
			f.Close()
			os.Remove(path)
		}
	}()
	var total int
	for i := range n {
		data, err := line(i)
		if err != nil {
			return err
		}
		total += len(data) + 1
		if total > 8<<20 {
			return errors.New("saved inputs exceed 8 MiB, reduce --max-inputs")
		}
		if _, err = f.Write(append(data, '\n')); err != nil {
			return err
		}
	}
	if err = f.Close(); err != nil {
		return err
	}
	ok = true
	return nil
}
