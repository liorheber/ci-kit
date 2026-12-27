package prove

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestGoTracePrivateEntries(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip(err)
	}
	for _, layout := range []string{"gopath", "module", "standalone"} {
		module := layout == "module"
		ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		defer cancel()
		ctx, cleanup := withGoCache(ctx)
		defer cleanup()
		roots := [2]string{t.TempDir(), t.TempDir()}
		if layout == "gopath" {
			var dirs [3]string
			var err error
			ctx, dirs, err = workspaceRoots(ctx, t.TempDir(), "example.org/entry")
			if err != nil {
				t.Fatal(err)
			}
			for i := range roots {
				roots[i] = dirs[i]
				if err = os.MkdirAll(roots[i], 0700); err != nil {
					t.Fatal(err)
				}
			}
		}
		const body = `package entry
type job struct { key int }
//line other.go:78
func (j job) value() int {return j.key}
func (j job) unused() int {return -1}
func (j job) old() {}
`
		for side, root := range roots {
			put := func(name, src string) {
				if err := os.WriteFile(filepath.Join(root, name), []byte(src), 0600); err != nil {
					t.Fatal(err)
				}
			}
			if module {
				put("go.mod", "module example.org/entry\n\ngo 1.22\n")
				put("entry_test.go", "package entry\nimport _ \"nonexistent\"\n")
			}
			put("private.go", body)
			public := `package entry
func Public(k int) int {j:=job{k}; `
			if side == 0 {
				public += "j.old();"
			}
			put("api.go", public+"return j.value()}\n")
		}
		r := comparison{Report: &Report{Coverage: []Coverage{
			{Function: "Public", Path: "api.go", Compared: 1},
			{Function: "job.value", Path: "private.go"},
			{Function: "job.unused", Path: "private.go"},
			{Function: "job.old", Path: "private.go"},
		}}, ctx: ctx, options: Options{Explore: true}, roots: roots}
		in := Input{Args: []any{7}}
		normal := Outcome{Kind: "return", Value: 7}
		r.keepGoExample(&r.Coverage[0], in, normal, normal)
		r.traceGoCallers()
		if r.Coverage[1].EnteredVia == nil || r.Coverage[1].EnteredVia.Function != "Public" ||
			r.Coverage[1].Compared != 0 || r.Coverage[2].EnteredVia != nil || r.Coverage[3].EnteredVia != nil {
			t.Fatal(layout, encode(r.Coverage), ctx.Value(goCacheKey{}).(*goCache).failures)
		}
		r.Coverage[1].EnteredVia = nil
		r.goExamples = nil
		r.keepGoExample(&r.Coverage[0], in, normal, Outcome{Kind: "return", Value: 8})
		r.traceGoCallers()
		if r.Coverage[1].EnteredVia != nil {
			t.Fatal("traced result did not match")
		}
		for _, root := range roots {
			data, err := os.ReadFile(filepath.Join(root, "private.go"))
			entries, _ := os.ReadDir(root)
			want := 2
			if module {
				want = 4
			}
			if err != nil || string(data) != body || len(entries) != want {
				t.Fatal(err, entries)
			}
		}
	}
}

func TestGoAutomaticCallerScope(t *testing.T) {
	c := &Coverage{Path: "caller.go", Function: "Trigger"}
	normal := Outcome{Kind: "return", Value: 1}
	for _, tc := range []struct {
		o    Options
		src  string
		want int
	}{
		{Options{}, "generated", 1},
		{Options{}, "chosen", 0},
		{Options{}, "recorded", 0},
		{Options{}, "contract", 0},
		{Options{Replay: "specific"}, "generated", 0},
		{Options{RecordedOnly: true}, "generated", 0},
		{Options{Explore: true}, "chosen", 1},
	} {
		r := comparison{options: tc.o}
		r.keepGoExample(c, Input{Source: tc.src}, normal, normal)
		if len(r.goExamples[c]) != tc.want {
			t.Fatalf("unexpected tracing of %s with %+v", tc.src, tc.o)
		}
	}
}
