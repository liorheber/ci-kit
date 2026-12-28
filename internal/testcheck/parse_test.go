package testcheck

import (
	"strings"
	"testing"
)

func cases(names ...string) []*Test {
	list := []*Test{}
	for _, n := range names {
		file, name, _ := strings.Cut(n, "::")
		list = append(list, &Test{ID: n, Path: file, Name: name})
	}
	return list
}

func state(b batch, id string) string { return b.results[id].state + "|" + b.results[id].message }

func TestParseGo(t *testing.T) {
	tests := cases("a_test.go::TestA", "a_test.go::TestB", "a_test.go::TestC")
	b := parseGo(processResult{code: 1, stdout: []byte(`{"Action":"run","Test":"TestA"}
{"Action":"output","Test":"TestA","Output":"=== RUN   TestA\n"}
{"Action":"output","Test":"TestA/case","Output":"    a_test.go:9: got 20, want 18\n"}
{"Action":"output","Test":"TestA/case","Output":"    --- FAIL: TestA/case (0.00s)\n"}
{"Action":"fail","Test":"TestA/case"}
{"Action":"fail","Test":"TestA"}
{"Action":"pass","Test":"TestB"}
{"Action":"output","Test":"TestX","Output":"panic: boom\n"}
{"Action":"fail"}
`)}, tests)
	if state(b, tests[0].ID) != "fail|a_test.go:9: got 20, want 18" || state(b, tests[1].ID) != "pass|" || len(b.results) != 2 {
		t.Fatalf("%+v", b)
	}
	// Older Go prints build errors as text and newer Go wraps them in JSON.
	for _, p := range []processResult{
		{code: 1, stderr: []byte("# pkg [pkg.test]\n./a_test.go:3:7: undefined: Discount\n"), stdout: []byte(`{"Action":"output","Output":"FAIL\tpkg [build failed]\n"}`)},
		{code: 1, stdout: []byte(`{"Action":"build-output","Output":"./a_test.go:3:7: undefined: Discount\n"}`)},
	} {
		if b := parseGo(p, tests); !b.unbuilt || b.problem != "./a_test.go:3:7: undefined: Discount" || len(b.results) != 0 {
			t.Fatalf("%+v", b)
		}
	}
	setup := processResult{code: 1, stderr: []byte("# pkg\npackage pkg (test)\n\timports pkg/new: no non-test Go files in /x\n"), stdout: []byte(`{"Action":"output","Output":"FAIL\tpkg [setup failed]\n"}`)}
	if b := parseGo(setup, tests); !b.unbuilt || !strings.Contains(b.problem, "no non-test Go files") {
		t.Fatalf("%+v", b)
	}
}

func TestParseJest(t *testing.T) {
	tests := cases("a.test.ts::cart > total", "a.test.ts::adds %i", "a.test.ts::new", "a.test.ts::again", "b.test.ts::x")
	raw := `{"testResults":[
{"name":"/snap/a.test.ts","assertionResults":[
 {"ancestorTitles":["cart"],"title":"total","status":"failed","failureMessages":["\u001b[31mAssertionError: expected 20 to be 18\u001b[39m\n    at x"]},
 {"ancestorTitles":[],"title":"adds 1","status":"passed"},{"ancestorTitles":[],"title":"adds 2","status":"failed","failureMessages":["Error: no"]},
 {"ancestorTitles":[],"title":"new","status":"failed","failureMessages":["TypeError: (0 , _price.discount) is not a function"]},
 {"ancestorTitles":[],"title":"again","status":"passed","invocations":2}]},
{"name":"/snap/b.test.ts","status":"failed","message":"Error: Cannot find module './gone'","assertionResults":[]}]}`
	b := parseJest(processResult{}, []byte(raw), "jest", "/snap", tests)
	for id, want := range map[string]string{
		tests[0].ID: "fail|AssertionError: expected 20 to be 18", tests[1].ID: "fail|Error: no",
		tests[2].ID: "absent|TypeError: discount is not a function", tests[3].ID: "retry|Passed only after a retry.",
	} {
		if state(b, id) != want {
			t.Errorf("%s: %q", id, state(b, id))
		}
	}
	if len(b.results) != 4 || b.why(tests[4]) != "Error: Cannot find module './gone'" {
		t.Fatalf("%+v", b)
	}
	if b := parseJest(processResult{stderr: []byte("bad config\n")}, nil, "jest", "/snap", tests); b.problem != "bad config" {
		t.Fatal(b.problem)
	}
}

func TestParsePytest(t *testing.T) {
	tests := cases("py/test_a.py::test_one", "py/test_a.py::TestB::test_two", "py/test_a.py::test_crash", "py/test_new.py::test_three")
	b := parsePytest(processResult{}, []byte(`{"path":"/snap/py/test_a.py","name":"test_one","when":"call","outcome":"passed"}
{"path":"/snap/py/test_a.py","name":"test_one","when":"call","outcome":"failed","message":"assert 20 == 18"}
{"path":"/snap/py/test_a.py","name":"TestB::test_two","when":"call","outcome":"failed","message":"AttributeError: module 'price' has no attribute 'discount'"}
{"path":"/snap/py/test_a.py","name":"test_crash","when":"call","outcome":"failed","message":"AttributeError: 'NoneType' object has no attribute 'id'"}
{"path":"/snap/py/test_new.py","when":"collect","outcome":"failed","message":"ImportError: cannot import name 'x'"}
{"leaks":[]}
`), "/snap", tests)
	if state(b, tests[0].ID) != "fail|assert 20 == 18" || b.results[tests[1].ID].state != "absent" || b.results[tests[2].ID].state != "fail" || b.why(tests[3]) != "ImportError: cannot import name 'x'" || b.leak != "" {
		t.Fatalf("%+v", b)
	}
	if b := parsePytest(processResult{}, []byte(`{"leaks":["src/price.py"]}`), "/snap", tests); b.leak != "src/price.py" {
		t.Fatalf("%+v", b)
	}
}

func TestNodeFlags(t *testing.T) {
	for script, want := range map[string]string{
		"node --import tsx --test": "--import tsx", "tsx --test src": "--import tsx", "vitest": "",
		"NODE_ENV=test node --experimental-strip-types --env-file=.env --test-reporter=spec --test": "--experimental-strip-types --env-file=.env",
	} {
		if got := strings.Join(nodeFlags(script), " "); got != want {
			t.Errorf("%s: %q", script, got)
		}
	}
}

func TestTitlesFindTheirDefinition(t *testing.T) {
	tests := cases("a.test.ts::unreadable > one", "a.test.ts::unreadable > two", "a.test.ts::price > %s", "a.test.ts::twice", "a.test.ts::adds %i", "a.test.ts::adds %s")
	peers := []string{"price > discounts", "twice", "twice"}
	for _, test := range tests {
		peers = append(peers, test.Name)
	}
	for _, test := range tests {
		test.peers = peers
	}
	c := collector{}
	for _, r := range []struct{ parent, title, state string }{
		{"built at run time", "one", "pass"}, {"x", "two", "pass"}, {"y", "two", "fail"},
		{"price", "small", "pass"}, {"price", "discounts", "fail"},
		{"", "twice", "pass"}, {"", "twice", "fail"},
		{"", "adds 1", "pass"}, {"", "adds x", "fail"},
	} {
		names := []string{r.title}
		if r.parent != "" {
			names = []string{r.parent, r.title}
		}
		c.add("a.test.ts", names, outcome{state: r.state})
	}
	b := batch{results: map[string]outcome{}}
	c.assign(&b, tests)
	for i, want := range []string{"pass", "fail", "pass", "unclear", "unclear", "unclear"} {
		if got := b.results[tests[i].ID].state; got != want {
			t.Errorf("%s: %q, want %q", tests[i].Name, got, want)
		}
	}
}

// None of these show that the test's own expectation failed.
func TestMissingCodeIsNotAFailure(t *testing.T) {
	for message, want := range map[string]string{
		"AssertionError: expected [Function] to throw error including 'negative' but got '(0 , __vi_import_0__.check) is …'":         "absent",
		"expect(received).toThrow(expected)\n\nExpected substring: \"negative\"\nReceived message: \"shop.check is not a function\"": "absent",
		"TypeError: Cannot read properties of undefined (reading 'max')\n    at /snap/old/src/a.test.ts:4:9":                         "absent",
		"TypeError: Cannot read properties of undefined (reading 'id')\n    at total (/snap/old/src/cart.ts:9:2)":                    "fail",
		"Error: The property \"fee\" is not defined on the object.":                                                                  "absent",
		"Property `fee` does not exist in the provided object":                                                                       "absent",
		"test did not finish before its parent and was cancelled":                                                                    "absent",
		"AssertionError: expected 20 to be 18\n    at is not a function (x.ts)":                                                      "fail",
	} {
		if got := failure(message, "", "src/a.test.ts"); got.state != want {
			t.Errorf("%q: %+v", message, got)
		}
	}
	for message, want := range map[string]bool{
		"AttributeError: <module 'shop' from 'shop.py'> does not have the attribute 'fee'": true,
		"AttributeError: 'module' object at shop has no attribute 'fee'":                   true,
		"TypeError: price() takes from 1 to 2 positional arguments but 3 were given":       true,
		"TypeError: Cart() takes no arguments":                                             true,
		"assert 20 == 18":                                                                  false,
	} {
		if pyAbsent.MatchString(message) != want {
			t.Error(message)
		}
	}
}

func TestVitestHooksAndRetries(t *testing.T) {
	tests := cases("a.test.ts::hooked", "b.test.ts::retried", "c.test.ts::skipped")
	raw := `{"testResults":[
{"name":"/snap/a.test.ts","status":"failed","message":"Error: no database","assertionResults":[{"title":"hooked","status":"skipped"}]},
{"name":"/snap/b.test.ts","status":"passed","assertionResults":[{"title":"retried","status":"passed","failureMessages":["Error: once"]}]},
{"name":"/snap/c.test.ts","status":"passed","assertionResults":[{"title":"skipped","status":"skipped"}]}]}`
	b := parseJest(processResult{code: 1}, []byte(raw), "vitest", "/snap", tests)
	if state(b, tests[0].ID) != "fail|Error: no database" || b.results[tests[1].ID].state != "retry" || b.results[tests[2].ID].state != "skip" {
		t.Fatalf("%+v", b.results)
	}
}
