package prove

import (
	"regexp"
	"testing"
)

func TestPythonPatternExamples(t *testing.T) {
	ctx, root := pythonFixture(t, map[string]string{"codes.py": `import re
raise RuntimeError("discovery must not import")
SKU = re.compile(r"^[A-Z]{2}-\d{4}$")
COUNT = 8
def product(code):
    return SKU.match(code)
def version(tag):
    return re.search(r"v\d+\.\d+", tag)
def branch(key):
    return re.fullmatch(r"(?:rc-|pre-)[a-z]{3,6}/[0-9]+", key)
def pin(value):
    return len(value) == COUNT and value.startswith("ID-") and value[3:].isdigit()
class Codes:
    REF = re.compile(r"R([1-9]\d{2})")
    def reference(self, number):
        return self.REF.fullmatch(number)
def bounded(code):
    return re.match(r"(a{64}){999999999999999999999}", code) or re.match(r"safe-\w{5}", code)
`})
	targets, err := pythonTargets(ctx, root, "codes.py", []int{})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"product":         `^[A-Z]{2}-\d{4}$`,
		"version":         `v\d+\.\d+`,
		"branch":          `^(rc-|pre-)[a-z]{3,6}/[0-9]+$`,
		"pin":             `^ID-\d{5}$`,
		"Codes.reference": `^R[1-9]\d{2}$`,
		"bounded":         `^safe-\w{5}$`,
	}
	for _, target := range targets {
		pattern, ok := want[target.Name]
		if !ok {
			continue
		}
		re := regexp.MustCompile(pattern)
		for _, input := range target.Inputs {
			if len(input.Args) != 1 {
				continue
			}
			if s, ok := input.Args[0].(string); ok && re.MatchString(s) {
				delete(want, target.Name)
				break
			}
		}
	}
	if len(want) != 0 {
		t.Fatalf("missing examples for %v", want)
	}
}

func TestPythonPatternSubjects(t *testing.T) {
	ctx, root := pythonFixture(t, map[string]string{"text.py": `import re
raise RuntimeError("discovery must not import")
def replace(text, replacement):
    expr = r"(?i)ref:[^a-zA-Z]{3}"
    return re.sub(expr, replacement, text)
def compiled(text):
    sep = re.compile(r"CODE-\d{3}")
    return sep.subn("-", string=text)
def inline(text):
    return re.compile(r"(?i:tag)-[^\d\s_]+?").findall(text)
def keyword(text):
    return re.split(pattern=r"sep:\d{3}", string=text)
def skip(text):
    return re.search(r"[^a-\d]", text) or re.search(r"(?", text)
`})
	targets, err := pythonTargets(ctx, root, "text.py", []int{})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"replace": "aref:111bref:111", "compiled": "aCODE-111bCODE-111", "inline": "atag-abtag-a", "keyword": "asep:111bsep:111"}
	for _, target := range targets {
		for _, input := range target.Inputs {
			if value, ok := want[target.Name]; ok && len(input.Args) > 0 && input.Args[0] == value {
				delete(want, target.Name)
			}
		}
	}
	if len(want) != 0 {
		t.Fatalf("missing pattern subjects %v", want)
	}
}

func TestPythonSubstitutionBoundaries(t *testing.T) {
	// A metacharacter must occur both in the separator and in the subject.
	// A second transformation consumes an alias of the normalized subject.
	const src = `import re
def split_fields(payload, *, marker: str = ";"):
    cleaned = payload.strip()
    fields = re.sub(re.escape(marker) + "+", " ", cleaned)
    return fields.split()
def headings(payload):
    words = re.compile(r"\b[a-z]")
    return words.sub(lambda m: m.group().upper(), payload.title())
def not_regex(payload):
    return payload.sub("x", "y")
def unrelated(payload):
    payload = "constant"
    return re.sub("x", "y", payload)
`
	ctx, root := pythonFixture(t, map[string]string{"events.py": src})
	targets, err := pythonTargets(ctx, root, "events.py", []int{})
	if err != nil || len(targets) != 4 {
		t.Fatal(err, targets)
	}
	var coupled, transitions bool
	caseBoundary := regexp.MustCompile(`[A-Z]{2}[a-z]`)
	repeated := regexp.MustCompile(`[a-z]\.\.[A-Z]`)
	for _, target := range targets {
		if len(target.Inputs) > 96 {
			t.Fatal(target.Name, len(target.Inputs))
		}
		for _, in := range target.Inputs {
			if len(in.Args) != 1 {
				continue
			}
			s, ok := in.Args[0].(string)
			if !ok {
				continue
			}
			mixed := caseBoundary.MatchString(s)
			switch target.Name {
			case "split_fields":
				if in.Kwargs["marker"] == "." && repeated.MatchString(s) {
					out, err := pythonRun(ctx, root, target, []Input{in})
					if err != nil || len(out) != 1 || out[0].Kind != "return" || encode(out[0].Value) != `["a","B","1"]` {
						t.Fatal(err, out)
					}
					coupled = true
				}
			case "headings":
				transitions = transitions || mixed
			default:
				if mixed {
					t.Fatalf("unrelated string transformation was sampled for %s", target.Name)
				}
			}
		}
	}
	if !coupled || !transitions {
		t.Fatalf("missing probes: dynamic delimiter %v, case boundaries %v", coupled, transitions)
	}
}
