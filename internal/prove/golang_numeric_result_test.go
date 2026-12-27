package prove

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestGoNumericCollections(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go unavailable")
	}
	const src = `package sample
import "math"

type Fixed float32
type Coefficient complex128
func (Coefficient) MarshalJSON() ([]byte,error) { return []byte("12"),nil }
type Layer []complex128
func (*Layer) MarshalText() ([]byte,error) { return []byte("layer"),nil }
type Channel []float64
func (Channel) MarshalJSON() ([]byte,error) { return []byte("17"),nil }
type Cycle []Cycle

func Build(mode string) interface{} {
	switch mode {
	case "float": return map[string][]Fixed{"nil":nil,"empty":{},"data":{0.1, Fixed(math.NaN()),Fixed(math.Inf(-1))}}
	case "complex": return [1][]complex64{{complex(2,float32(math.Inf(1)))}}
	case "ordinary": return [2]float64{1,2}
	case "literal": return []map[string]string{{"$float":"NaN"}}
	case "empty": return []complex128{}
	case "codec": return []Coefficient{1i}
	case "pointer-codec": return []Layer{{1i}}
	case "top-codec": return Channel{math.NaN()}
	case "mixed": return []interface{}{math.NaN(), "other"}
	case "key": return map[int]complex128{1:1i}
	case "utf8": return map[string]complex128{"\xff":2i}
	case "opaque": return struct{ private bool; Data []complex128 }{true,[]complex128{1i}}
	case "large": return make([]complex128, 1000)
	case "nodes": return make([]complex128, 4097)
	case "cycle": x:=make(Cycle,1);x[0]=x;return x
	}
	return nil
}
func Pair() (string, []complex128, []float64,error) {return "ok",[]complex128{complex(math.NaN(),-3)}, []float64{math.Inf(1)}, nil}
`
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "values.go"), []byte(src), 0600); err != nil {
		t.Fatal(err)
	}
	var inputs []Input
	var expected []string
	for _, tc := range []struct{ mode, value string }{
		{"float", `{"kind":"return","value":{"data":[0.1,{"$float":"NaN"},{"$float":"-Inf"}],"empty":[],"nil":null},"after":{"numeric_results":{"0":"map[string][]float32"}}}`},
		{"complex", `{"kind":"return","value":[[{"$complex":[2,{"$float":"+Inf"}]}]],"after":{"numeric_results":{"0":"[1][]complex64"}}}`},
		{"ordinary", `{"kind":"return","value":[1,2]}`},
		{"literal", `{"kind":"return","value":[{"$float":"NaN"}]}`},
		{"empty", `{"kind":"return","value":[]}`},
		{"codec", `{"kind":"return","value":[12]}`},
		{"pointer-codec", `{"kind":"return","value":["layer"]}`},
		{"top-codec", `{"kind":"return","value":17}`},
	} {
		inputs = append(inputs, Input{Args: []any{tc.mode}})
		expected = append(expected, tc.value)
	}
	inputs = append(inputs, Input{Step: "Pair"})
	expected = append(expected, `{"kind":"return","value":["ok",[{"$complex":[{"$float":"NaN"},-3]}],[{"$float":"+Inf"}]],"after":{"numeric_results":{"1":"[]complex128","2":"[]float64"}}}`)
	for _, mode := range []string{"mixed", "key", "utf8", "opaque", "large", "nodes", "cycle"} {
		inputs = append(inputs, Input{Args: []any{mode}})
		expected = append(expected, `{"kind":"unsupported","value":"go_result"}`)
	}
	out, err := goRun(context.Background(), root, Target{Path: "values.go", Name: "Build"}, inputs)
	if err != nil {
		t.Fatal(err)
	}
	for i, x := range out {
		if got := encode(x); got != expected[i] {
			t.Errorf("%s: got %.512s, want %s", encode(inputs[i]), got, expected[i])
		}
	}
}
