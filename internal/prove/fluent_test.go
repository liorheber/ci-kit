package prove

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestPrepareValidation(t *testing.T) {
	const pair = `"args":[],"prepare":[{"function":"enable","args":[]}]`
	for _, s := range []string{
		`{"path":"a.js","function":"A.go",` + pair + `}`,
		`{"path":"a.py","function":"go",` + pair + `}`,
		`{"path":"a.py","function":"A.go",` + pair + `,"prior_args":[[]]}`,
		`{"path":"a.py","function":"A._go",` + pair + `}`,
		`{"path":"a.py","function":"A.go","args":[],"prepare":[{"property":"_hidden"}]}`,
		`{"path":"a.py","function":"A.go","args":[],"prepare":[{"property":"a.b"}]}`,
	} {
		var c Case
		if json.Unmarshal([]byte(s), &c) == nil && c.validate() == nil {
			t.Fatal(s)
		}
	}
	s := `{"path":"a.py","function":"A.go",` + pair + `}`
	var c Case
	if err := json.Unmarshal([]byte(s), &c); err != nil || c.validate() != nil {
		t.Fatal(c, err)
	}
	if _, err := sequenceCases([]Case{c}); err == nil {
		t.Fatal("prepare accepted in a sequence")
	}
	if _, ok := aiCall(s); ok {
		t.Fatal("model selected a preparation operation")
	}
}

func TestPythonPrepareAndIterators(t *testing.T) {
	ctx, root := pythonFixture(t, map[string]string{"meter.py": `import itertools
class Meter:
    def __init__(self, n):
        self.n = n
    def bump(self, opts):
        self.n += opts.pop('delta')
    def reading(self):
        return self.n
def seq(n):
    return iter(range(n))
async def aseq(n):
    for i in range(n):
        yield i
`})
	var c Case
	if err := json.Unmarshal([]byte(`{"path":"meter.py","function":"Meter().reading","args":[{"args":[10]}],"prepare":[{"function":"bump","args":[{"delta":4}]}]}`), &c); err != nil {
		t.Fatal(err)
	}
	out, err := pythonRun(ctx, root, Target{Path: c.Path, Name: c.Function}, []Input{c.Input})
	if err != nil || encode(out[0].Value) != "14" || !strings.Contains(encode(out[0].After), `"prepare":[{"args":[{}],"function":"bump"}]`) {
		t.Fatal(encode(out), err)
	}
	for _, fn := range []string{"seq", "aseq"} {
		out, err := pythonRun(ctx, root, Target{Path: c.Path, Name: fn}, []Input{{Args: []any{512}}, {Args: []any{513}}})
		if err != nil || out[0].Kind != "return" || !strings.Contains(encode(out[0]), "510,511]") || out[1].Kind != "unsupported" {
			t.Fatal(fn, err)
		}
	}
}
