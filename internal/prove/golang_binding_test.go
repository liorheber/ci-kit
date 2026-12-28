package prove

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestGoStructuredReceiver(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go unavailable")
	}
	root := t.TempDir()
	for path, src := range map[string]string{
		"meter.go": `package meter
import "math"
type Meter struct {InitialValue int ` + "`json:\"initial_value,omitempty\"`" + `; Skip int ` + "`json:\"-\"`" + `}
type Reading float64
type Phase complex128
func (m *Meter) Read(x map[string]int) (reading Reading, phase Phase, err error) {
	m.InitialValue += x["step"]
	return Reading(math.Inf(1)), Phase(complex(float64(m.InitialValue), 1)), nil
}
func (m *Meter) Stop() chan int {return make(chan int)}
type Options struct {F func(); Value int}
func (opts *Options) Configure() Options {opts.Value++;return *opts}
func (opts *Options) Register() {opts.F=func(){}}
type Custom struct {LogLevel int ` + "`json:\"log_level\"`" + `}
func (c *Custom) UnmarshalJSON(b []byte) error {
	if string(b) == "{\"LogLevel\":1}" {c.LogLevel=5}
	return nil
}
func Check(c Custom) int {return c.LogLevel}
`,
		"meter_test.go": `package meter
func example() {
	(&Meter{InitialValue:17}).Read(map[string]int{"step":4})
	(&Meter{InitialValue:f()}).Read(map[string]int{"step":4})
	(&Meter{hidden:123}).Read(nil)
}
`,
		"other_test.go": `package meter_test
import "example.org/meter"
func example() {
	(&meter.Meter{InitialValue:18}).Read(map[string]int{"step":4})
}
`,
	} {
		if err := os.WriteFile(filepath.Join(root, path), []byte(src), 0600); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cleanup := withGoCache(context.Background())
	defer cleanup()
	inputs := (&goPackage{name: "meter"}).goTestInputs(root, "example.org/meter")["Meter.Read"]
	if len(inputs) != 2 || encode(inputs[0].Args) != `[{"InitialValue":17},{"step":4}]` || encode(inputs[1].Args) != `[{"InitialValue":18},{"step":4}]` {
		t.Fatalf("bad extracted methods %s", encode(inputs))
	}
	for _, arg := range []map[string]int{
		{"initial_value": 17}, {"InitialValue": 17, "initial_value": 18}, {"Skip": 1}, {"missing": 1},
	} {
		inputs = append(inputs, Input{Args: []any{arg, map[string]int{"step": 4}}})
	}
	inputs = append(inputs,
		Input{Args: []any{map[string]int{}, "wrong"}},
		Input{Step: "Meter.Stop", Args: []any{map[string]int{}}},
		Input{Step: "Options.Register", Args: []any{map[string]int{}}},
		Input{Step: "Check", Args: []any{map[string]int{"LogLevel": 1}}},
	)
	out, err := goRun(ctx, root, Target{Path: "meter.go", Name: "Meter.Read"}, inputs)
	if err != nil {
		t.Fatal(err)
	}
	if got := encode(out[0]); got != `{"kind":"return","value":[{"$float":"+Inf"},{"$complex":[21,1]}],"after":{"args":[{"initial_value":21},{"step":4}]}}` || encode(out[2]) != got || encode(out[1]) == got {
		t.Fatal(encode(out))
	}
	for i, want := range []string{"go_receiver", "go_receiver", "go_receiver", "go_argument", "go_result", "go_snapshot"} {
		if got := out[3+i]; got.Kind != "unsupported" || got.Value != want {
			t.Fatalf("want %s, got %s", want, encode(got))
		}
	}
	if encode(out[9].Value) != "5" {
		t.Errorf("rewrote custom unmarshaler input: %s", encode(out[9]))
	}
	options, err := goRun(ctx, root, Target{Path: "meter.go", Name: "Options.Configure"}, []Input{{Args: []any{map[string]int{"Value": 10}}}})
	if err != nil || encode(options) != `[{"kind":"return","value":{"F":null,"Value":11},"after":{"args":[{"F":null,"Value":11}]}}]` {
		t.Errorf("nil callback: %v %s", err, encode(options))
	}
	replay, err := goRun(ctx, root, Target{Path: "meter.go", Name: "Meter.Read"}, inputs[:1])
	if err != nil || encode(replay) != encode(out[:1]) {
		t.Errorf("replay %v %s", err, encode(replay))
	}
}
