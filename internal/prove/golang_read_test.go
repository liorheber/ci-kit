package prove

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestGoObserveConcreteResult(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip(err)
	}
	const src = `package sample
import "net/http"
type report struct { n int }
func Build() *report { return &report{7} }
func (r *report) Count() int {return r.n}
func (r report) private() int {return r.n}
func (r *report) Crash() int {panic("fail")}
func (r *report) Append(n int) int {return n}
func (r *report) State() *report { return r }
func Absent() *report {return nil}
type site struct{ price int }
func NewSite() *site {return &site{201}}
func (s *site) ServeHTTP(w http.ResponseWriter,r *http.Request){w.WriteHeader(s.price)}
type public struct { N int }
func Make() public {return public{7}}
func (p public) Value()int{return p.N}
`
	ctx, cleanup := withGoCache(context.Background())
	defer cleanup()
	for i, want := range []string{"7", "9"} {
		root := t.TempDir()
		if err := os.WriteFile(filepath.Join(root, "view.go"), []byte(strings.ReplaceAll(src, "{7}", "{"+want+"}")), 0600); err != nil {
			t.Fatal(err)
		}
		targets, err := goTargets(ctx, root, "view.go", []int{4, 12, 15})
		if err != nil {
			t.Fatal(err)
		}
		byName := map[string]Target{}
		for _, target := range targets {
			byName[target.Name] = target
		}
		build, site := byName["Build"], byName["NewSite"]
		if len(build.Inputs) < 2 || build.Inputs[0].Kwargs["$read"] != "Count" || len(site.Inputs) == 0 || site.Inputs[0].Kwargs["$serve"] != "/" || strings.Contains(encode(byName["Make"]), "$read") {
			t.Fatal(encode(targets))
		}
		batch := []Input{build.Inputs[0], site.Inputs[0], {Args: []any{}}, build.Inputs[0], build.Inputs[0]}
		batch[1].Step = "NewSite"
		batch[3].Typed = false
		batch[4].Step = "Absent"
		for _, method := range []string{"private", "Crash", "Append", "State", "Unknown"} {
			batch = append(batch, Input{Typed: true, Args: []any{}, Kwargs: map[string]any{"$read": method}})
		}
		out, err := goRun(ctx, root, build, batch)
		if err != nil || len(out) != len(batch) || encode(out[0].Value) != `{"method":"Count","value":`+want+"}" || out[1].Kind != "return" || !strings.Contains(encode(out[1].Value), "201") {
			t.Fatal(i, err, encode(out))
		}
		for _, bad := range out[2:] {
			if bad.Kind != "unsupported" {
				t.Fatal(encode(bad))
			}
		}
	}
}
