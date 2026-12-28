package testcheck

import (
	"context"
	"encoding/xml"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// commandRunner supports any other test tool, one file at a time. A JUnit
// report separates a failed expectation from a broken build.
type commandRunner struct{ template string }

func (commandRunner) label() string { return "command" }

var plainWord = regexp.MustCompile(`^[\w@%+=:,./-]+$`)

func quote(s string) string {
	if plainWord.MatchString(s) {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func shellFiles(files []string) string {
	quoted := make([]string, len(files))
	for i, f := range files {
		if strings.HasPrefix(f, "-") {
			f = "./" + f
		}
		quoted[i] = quote(f)
	}
	return strings.Join(quoted, " ")
}

func (r commandRunner) command(g *group, tests []*Test) string {
	return strings.ReplaceAll(r.template, "{files}", shellFiles(relativeFiles(g, tests)))
}

func (r commandRunner) run(ctx context.Context, s snapshot, g *group, tests []*Test) batch {
	total := batch{results: map[string]outcome{}, files: map[string]string{}}
	for _, t := range tests {
		b := timed(func() batch {
			report, done, err := reportFile("xml")
			if err != nil {
				return batch{problem: err.Error()}
			}
			defer done()
			line := strings.ReplaceAll(r.command(g, []*Test{t}), "{report}", quote(filepath.ToSlash(report)))
			p := execute(ctx, filepath.Join(s.root, filepath.FromSlash(g.dir)), environment(s.repo.root, s.root), "sh", "-c", line)
			b := batch{results: map[string]outcome{}, code: p.code, problem: p.trouble("sh")}
			if b.problem != "" {
				return b
			}
			message := firstLines(string(p.stderr)+string(p.stdout), 3)
			if !strings.Contains(r.template, "{report}") {
				if p.code == 0 {
					b.results[t.ID] = outcome{state: "pass"}
				} else {
					b.results[t.ID] = outcome{state: "exit", message: message}
				}
				return b
			}
			raw, err := os.Open(report)
			if err != nil {
				b.problem = "The command wrote no report to {report}. " + message
				return b
			}
			defer raw.Close()
			cases, err := parseJUnit(io.LimitReader(raw, maxOutput))
			if err != nil || len(cases) == 0 {
				b.problem = "The report lists no tests. " + message
				return b
			}
			for _, o := range cases {
				b.merge(t.ID, o)
			}
			return b
		})
		total.seconds += b.seconds
		total.code = max(total.code, b.code)
		if b.problem != "" {
			total.files[t.Path] = b.problem
		}
		for id, o := range b.results {
			total.results[id] = o
		}
	}
	return total
}

func parseJUnit(in io.Reader) (map[string]outcome, error) {
	dec, cases := xml.NewDecoder(in), map[string]outcome{}
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			return cases, nil
		}
		if err != nil {
			return cases, err
		}
		start, ok := tok.(xml.StartElement)
		if !ok || start.Name.Local != "testcase" {
			continue
		}
		type detail struct {
			Message string `xml:"message,attr"`
			Text    string `xml:",chardata"`
		}
		var c struct {
			Class   string  `xml:"classname,attr"`
			Name    string  `xml:"name,attr"`
			Failure *detail `xml:"failure"`
			Error   *detail `xml:"error"`
			Skipped *detail `xml:"skipped"`
		}
		if err := dec.DecodeElement(&c, &start); err != nil {
			return cases, err
		}
		text := func(d *detail) string {
			if strings.TrimSpace(d.Message) != "" {
				return firstLines(d.Message, 3)
			}
			return firstLines(d.Text, 3)
		}
		o := outcome{state: "pass"}
		switch {
		case c.Failure != nil:
			o = outcome{state: "fail", message: text(c.Failure)}
		case c.Error != nil:
			o = outcome{state: "absent", message: text(c.Error)}
		case c.Skipped != nil:
			o.state = "skip"
		}
		cases[c.Class+" > "+c.Name] = o
	}
}
