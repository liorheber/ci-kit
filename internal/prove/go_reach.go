package prove

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// A caller can enter a method that has no valid standalone receiver. Record
// this separately: an entry says nothing about lines inside the method.
type goReachKey struct{}

type goReachPlan struct {
	indices map[string]int
	files   map[string]bool
}

func (run *comparison) keepGoExample(c *Coverage, in Input, before, after Outcome) {
	// Automatic tracing uses successful generated inputs only. Never repeat
	// a recording, gate, replay or chosen call merely to collect coverage.
	if !run.options.Explore && (in.Source != "generated" || run.options.RecordedOnly || run.options.Replay != "") {
		return
	}
	if filepath.Ext(c.Path) != ".go" || len(in.Setup)+len(in.PriorArgs) > 0 ||
		before.Kind != "return" || after.Kind != "return" || before.opaque || after.opaque ||
		len(run.goExamples[c]) >= 3 || len(encode(in)) > 4096 || len(encode(before))+len(encode(after)) > 16384 {
		return
	}
	if run.goExamples == nil {
		run.goExamples = make(map[*Coverage][]candidate)
	}
	if len(run.goExamples) < 32 || len(run.goExamples[c]) != 0 {
		run.goExamples[c] = append(run.goExamples[c], candidate{c, in, before, after})
	}
}

// Run a separate build only for packages containing uncovered targets. The
// normal probe remains the authority for all comparisons and replays.
func (run *comparison) traceGoCallers() {
	if len(run.goExamples) == 0 {
		return
	}
	plans := map[string]*goReachPlan{}
	for i, c := range run.Coverage {
		if c.Compared > 0 || filepath.Ext(c.Path) != ".go" {
			continue
		}
		if !run.options.Explore && c.Rejections["nil_pointer"] == 0 {
			continue
		}
		dir := filepath.Dir(c.Path)
		p := plans[dir]
		if p == nil {
			p = &goReachPlan{map[string]int{}, map[string]bool{}}
			plans[dir] = p
		}
		if len(p.indices) < 128 {
			p.indices[filepath.Base(c.Path)+"\x00"+c.Function] = i
			p.files[filepath.Base(c.Path)] = true
		}
	}
	if len(plans) == 0 {
		return
	}
	deadline, _ := run.ctx.Deadline()
	remaining := time.Until(deadline)
	if remaining < 3*time.Second {
		return
	}
	ctx, cancel := context.WithTimeout(run.ctx, min(remaining/3, 12*time.Second))
	defer cancel()
	attempts := 0
	for round := 0; round < 3; round++ {
		for i := range run.Coverage {
			if ctx.Err() != nil || attempts >= 12 {
				return
			}
			c := &run.Coverage[i]
			examples := run.goExamples[c]
			dir := filepath.Dir(c.Path)
			plan := plans[dir]
			if plan == nil || len(examples) <= round {
				continue
			}
			x := examples[round]
			attempts++
			tracing := context.WithValue(ctx, goReachKey{}, plan)
			out, reason := pair(tracing, run.roots, Target{Path: c.Path, Name: c.Function}, []Input{x.input})
			if reason != "" || encode(out[0][0]) != encode(x.before) || encode(out[1][0]) != encode(x.after) {
				continue
			}
			for _, id := range out[0][0].entered {
				if id < 0 || id >= len(run.Coverage) {
					continue
				}
				target := &run.Coverage[id]
				n, ok := plan.indices[filepath.Base(target.Path)+"\x00"+target.Function]
				if !ok || n != id || filepath.Dir(target.Path) != dir || target.EnteredVia != nil {
					continue
				}
				for _, other := range out[1][0].entered {
					if other == id {
						target.EnteredVia = &CallerEvidence{Path: c.Path, Function: c.Function}
						// Give exploration a valid path through private state.
						// Only ordinary replays may establish a difference.
						if f := run.frontiers[c]; f != nil && x.input.plainSeed() && len(f.novel) < 8 {
							f.novel = append(f.novel, x.input)
						}
						break
					}
				}
			}
		}
	}
}

// Build an overlay in the disposable snapshot, never edit project source.
// Only function entry is instrumented. Physical token positions ignore
// //line directives and no names from project source enter the statement.
func goEntryOverlay(dir string, pkg *goPackage, plan *goReachPlan) (map[string]string, func(), error) {
	files := map[string]string{}
	cleanup := func() {
		for _, file := range files {
			os.Remove(filepath.Join(dir, file))
		}
	}
	for name := range plan.files {
		var data []byte
		var buf bytes.Buffer
		start := 0
		for _, d := range pkg.decls {
			if d.path != name || d.fn == nil || d.fn.Body == nil {
				continue
			}
			id, ok := plan.indices[name+"\x00"+goName(d.fn)]
			if !ok {
				continue
			}
			if data == nil {
				var err error
				data, err = os.ReadFile(filepath.Join(dir, name))
				if err != nil {
					return nil, cleanup, err
				}
			}
			pos := pkg.fs.PositionFor(d.fn.Body.Lbrace, false).Offset + 1
			if pos <= start || pos > len(data) || data[pos-1] != '{' {
				return nil, cleanup, fmt.Errorf("invalid function offset")
			}
			buf.Write(data[start:pos])
			fmt.Fprintf(&buf, "ciKitEntered(%d);", id)
			start = pos
		}
		if start == 0 {
			continue
		}
		buf.Write(data[start:])
		file, err := os.CreateTemp(dir, ".ci-kit-entry-*")
		if err != nil {
			return nil, cleanup, err
		}
		files[name] = filepath.Base(file.Name())
		if err = file.Chmod(0644); err == nil {
			_, err = file.Write(buf.Bytes())
		}
		if closeErr := file.Close(); err == nil {
			err = closeErr
		}
		if err != nil {
			return nil, cleanup, err
		}
	}
	return files, cleanup, nil
}

const goEntryProbe = `
var ciKitEntries struct {
	ciSync.Mutex
	active bool
	seen map[int]bool
}
func ciKitEntered(id int) {
	ciKitEntries.Lock()
	defer ciKitEntries.Unlock()
	if ciKitEntries.active { ciKitEntries.seen[id]=true }
}
func ciKitStartEntries() func() {
	ciKitEntries.Lock()
	ciKitEntries.seen=make(map[int]bool)
	ciKitEntries.active=true
	ciKitEntries.Unlock()
	return func(){
		ciKitEntries.Lock()
		defer ciKitEntries.Unlock()
		ciKitEntries.active=false
		var ids []int
		for id:=range ciKitEntries.seen{ids=append(ids,id)}
		ciJSON.NewEncoder(ciOS.Stdout).Encode(ids)
	}
}
`
