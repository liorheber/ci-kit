// Package rich presents bounded, deterministic views of ci-kit results.
// Markdown remains useful without a network connection or image support.
package rich

import (
	"errors"
	"flag"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"strings"
	"unicode"

	"github.com/liorheber/ci-kit/internal/githubx"
)

type Tone int

const (
	Info Tone = iota
	Good
	Caution
	Danger
)

type Cell struct {
	Label, Detail string
	Tone          Tone
}

type Row [3]Cell

// Highlight gives a decision and its supporting evidence the full card width.
type Highlight struct {
	Label, Title, Detail string
	Tone                 Tone
}

type View struct {
	Name, Title, Status string
	Tone                Tone
	Metrics             [3]string
	Columns             [3]string
	Rows                []Row
	Highlights          []Highlight
	Flow                bool
	// Focus contains the three equal panels created by pngdiff.
	Focus [3]image.Image
}

type Options struct {
	Dir              string
	Publish, Summary bool
}

func (o *Options) Flags(fs *flag.FlagSet, comments bool) {
	fs.StringVar(&o.Dir, "report-dir", "", "write a Markdown report and light and dark SVGs to this directory")
	fs.BoolVar(&o.Summary, "summary", false, "append the review to GITHUB_STEP_SUMMARY")
	if comments {
		fs.BoolVar(&o.Publish, "publish-assets", false, "publish report images on ci-kit-reports for a trusted PR comment (requires contents: write)")
	}
}

func (o Options) Validate(comment bool) error {
	if o.Publish && !comment {
		return errors.New("--publish-assets requires --comment")
	}
	if o.Summary && os.Getenv("GITHUB_STEP_SUMMARY") == "" {
		return errors.New("--summary requires GITHUB_STEP_SUMMARY")
	}
	return nil
}

func clean(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || r == 0xfffe || r == 0xffff {
			return ' '
		}
		return r
	}, s)
	return strings.Join(strings.Fields(s), " ")
}

func shorten(s string, n int) string {
	r := []rune(clean(s))
	if len(r) <= n {
		return string(r)
	}
	return string(r[:n/2-1]) + "…" + string(r[len(r)-n/2:])
}

// Only headings, metrics and column names are constants or counts. Cells can
// contain arbitrary paths or identifiers, so always quote them as data.
func (v View) Overview() string {
	var b strings.Builder
	for i, m := range v.Metrics {
		if i > 0 {
			b.WriteString(" · ")
		}
		fmt.Fprintf(&b, "**%s**", githubx.EscapeMarkdownInline(m))
	}
	if len(v.Rows) > 0 {
		fmt.Fprintf(&b, "\n\n| %s |\n| --- | --- | --- |\n", strings.Join(v.Columns[:], " | "))
		for _, row := range v.Rows {
			b.WriteString("|")
			for _, c := range row {
				label := shorten(c.Label, 40)
				if label == "" {
					label = "—"
				}
				label = githubx.EscapeInlineCodeTableCell(label)
				if c.Detail != "" {
					label += "<br>" + githubx.EscapeTableCell(shorten(c.Detail, 42))
				}
				fmt.Fprintf(&b, " %s |", label)
			}
			b.WriteByte('\n')
		}
	}
	return strings.TrimSpace(b.String())
}

// Insert keeps the command's verdict first and the full evidence below it.
func Insert(body, block string) string {
	if block == "" {
		return body
	}
	first, rest, _ := strings.Cut(body, "\n")
	// Avoid repeating the headline's file count on text-only comments.
	if metric, tail, ok := strings.Cut(block, "** · "); ok && strings.HasPrefix(metric, "**") && strings.HasSuffix(first, strings.TrimPrefix(metric, "**")) {
		block = tail
	}
	return first + "\n\n" + block + "\n\n" + strings.TrimLeft(rest, "\n")
}

func (v View) picture(root string) string {
	prefix := root + v.Name
	return fmt.Sprintf(`<picture>
  <source media="(prefers-color-scheme: dark)" srcset="%s.dark.svg">
  <img width="880" alt="%s" src="%s.light.svg">
</picture>`, prefix, escape(v.description()), prefix)
}

// Write returns the block for the sticky comment. Publishing is best effort.
// Never read images, templates or other content from the output directory.
func (o Options) Write(cwd, token, head string, v View, body string) (string, error) {
	block := v.Overview()
	if o.Dir != "" || o.Publish {
		light, dark := v.svg(false), v.svg(true)
		if o.Dir != "" {
			dir := o.Dir
			if !filepath.IsAbs(dir) {
				dir = filepath.Join(cwd, dir)
			}
			if err := os.MkdirAll(dir, 0700); err != nil {
				return "", err
			}
			for _, file := range []struct{ ext, data string }{
				{".light.svg", light}, {".dark.svg", dark}, {".md", Insert(body, v.picture("./"))},
			} {
				if err := save(dir, v.Name+file.ext, file.data); err != nil {
					return "", err
				}
			}
		}
		if o.Publish {
			if root := githubx.PublishReport(token, head, v.Name, light, dark); root != "" {
				block = v.picture(root)
				githubx.WriteOutput("report-images", "published")
			} else {
				githubx.WriteOutput("report-images", "fallback")
			}
		}
	}
	if o.Summary {
		f, err := os.OpenFile(os.Getenv("GITHUB_STEP_SUMMARY"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0600)
		if err != nil {
			return "", err
		}
		_, err = fmt.Fprintln(f, Insert(body, block))
		if err = errors.Join(err, f.Close()); err != nil {
			return "", err
		}
	}
	return block, nil
}

// Replace a previous export atomically without following file symlinks.
func save(dir, name, data string) error {
	f, err := os.CreateTemp(dir, ".ci-kit-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.WriteString(data)
	if err = errors.Join(err, f.Close()); err != nil {
		return err
	}
	return os.Rename(f.Name(), filepath.Join(dir, name))
}
