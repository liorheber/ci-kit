package prove

import (
	"regexp"
	"strings"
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

func TestPythonGuardedSubstitutions(t *testing.T) {
	const src = `import re
def clean(value):
    return value.strip().lower()
def labels(line, *, mark: str = "-"):
    subject = clean(line)
    if subject:
        return re.sub("[-_ ]", lambda m: mark, subject)
def alias(line, *, mark: str = "-"):
    def emit(m):
        return mark
    if line:
        word = clean(line)
    else:
        word = line
    return re.sub("[-_ ]", emit, word)
def shadowed(line, *, mark: str = "-"):
    return re.sub("[-_ ]", lambda mark: mark.group(), line)
def ambiguous(line, *, mark: str = "-"):
    word = line
    if mark:
        word = "fixed"
    return re.sub("[-_ ]", lambda m: mark, word)
def guarded(value):
    return re.search(r"(?<=id:)[0-9]{3}(?=;)", value) is not None
def negative(value):
    return re.search(r"(?<!#)SKU\d(?!x)", value) is not None
`
	ctx, root := pythonFixture(t, map[string]string{"shipment.py": src})
	ts, err := pythonTargets(ctx, root, "shipment.py", nil)
	if err != nil {
		t.Fatal(err)
	}
	found := map[string]bool{}
	for _, tt := range ts {
		if len(tt.Inputs) > 96 {
			t.Fatal(len(tt.Inputs))
		}
		for _, in := range tt.Inputs {
			if len(in.Args) != 1 {
				continue
			}
			switch tt.Name {
			case "guarded", "negative":
				if in.Args[0] != "id:000;" && in.Args[0] != "SKU1" {
					continue
				}
				got, err := pythonRun(ctx, root, tt, []Input{in})
				if err != nil || len(got) != 1 || got[0].Value != true {
					t.Fatal(err, got)
				}
			case "labels", "alias", "shadowed", "ambiguous":
				if in.Kwargs["mark"] != `\g<0>` {
					continue
				}
				if tt.Name == "shadowed" || tt.Name == "ambiguous" {
					t.Fatal(tt.Name, encode(in))
				}
				got, err := pythonRun(ctx, root, tt, []Input{in})
				if err != nil || len(got) != 1 || got[0].Value != `a\g<0>b\g<0>c\g<0>d.1\g<0>e` {
					t.Fatal(err, encode(got))
				}
			default:
				continue
			}
			found[tt.Name] = true
			break
		}
	}
	if len(found) != 4 {
		t.Fatal(found)
	}
}

func TestPythonTextHelperAssignments(t *testing.T) {
	const source = `import re
import textwrap
raise RuntimeError("static discovery must not import the project")
def compact(item, /):
    """Normalize an inventory label."""
    clean: str = textwrap.dedent(item)
    clean = clean.strip()
    return clean.replace(":", "-").upper()
def copy(item):
    saved = item
    item = "gone"
    return saved
def constant(item):
    saved = item
    saved = "gone"
    return saved.upper()
def branch(item):
    saved = item
    if saved:
        saved = "other"
    return saved
def comprehension(item):
    return "".join(item for item in ["x"])
def shadow(item):
    return (lambda item: item)("x")
def bind(item):
    return (item := "other")
@unknown
def decorated(item):
    return item.strip()
def wide(item):
    return item.replace(*[WIDE])
def long_chain(item):
CHAIN    return item
`
	code := strings.Replace(source, "WIDE", strings.Repeat(`"x",`, 140), 1)
	code = strings.Replace(code, "CHAIN", strings.Repeat("    item = item.strip()\n", 34), 1)
	names := []string{"compact", "copy", "constant", "branch", "comprehension", "shadow", "bind", "decorated", "wide", "long_chain"}
	for _, name := range names {
		code += "def inspect_" + name + "(label, *, mark=':'):\n" +
			"    return re.sub(r'SKU-[0-9]{4}', lambda m: mark, " + name + "(label))\n"
	}
	code += `def inspect_local(label, compact, *, mark=":"):
    return re.sub(r'SKU-[0-9]{4}', lambda m: mark, compact(label))
`
	ctx, root := pythonFixture(t, map[string]string{"inventory.py": code})
	ts, err := pythonTargets(ctx, root, "inventory.py", nil)
	if err != nil {
		t.Fatal(err)
	}
	var checked int
	for _, target := range ts {
		if !strings.HasPrefix(target.Name, "inspect_") {
			continue
		}
		checked++
		want := target.Name == "inspect_compact" || target.Name == "inspect_copy"
		var pattern, coupled bool
		for _, in := range target.Inputs {
			if len(in.Args) > 0 && in.Args[0] == "SKU-0000" {
				pattern = true
			}
			if in.Kwargs["mark"] == `\g<0>` {
				coupled = true
			}
		}
		if pattern != want || coupled != want || len(target.Inputs) > 96 {
			t.Errorf("%s: pattern=%v coupled=%v calls=%d, want both %v", target.Name, pattern, coupled, len(target.Inputs), want)
		}
	}
	if checked != len(names)+1 {
		t.Fatalf("checked %d wrappers", checked)
	}
}

func TestPythonTransformedSubjectAndOption(t *testing.T) {
	const src = `import re
def trim(data):
    token = data.strip()
    cleaned = token.removeprefix("code=")
    return cleaned.upper()
def report(data, *, separator=" "):
    value = trim(data)
    return re.sub("[^A-Z0-9]+", lambda match: separator, value)
`
	ctx, root := pythonFixture(t, map[string]string{"inventory.py": src})
	ts, err := pythonTargets(ctx, root, "inventory.py", []int{8})
	if err != nil || len(ts) != 1 {
		t.Fatal(err, ts)
	}
	for _, in := range ts[0].Inputs {
		if in.Kwargs["separator"] != "." {
			continue
		}
		got, err := pythonRun(ctx, root, ts[0], []Input{in})
		if err != nil || len(got) != 1 || got[0].Kind != "return" || got[0].Value != "A.B.1." {
			t.Fatal(err, got)
		}
		return
	}
	t.Fatal("missing paired subject and replacement")
}
