package prove

import (
	"context"
	"encoding/hex"
	"strings"
	"testing"
	"time"
)

func TestFXCallLimits(t *testing.T) {
	allowed := map[string]int{
		"a.py\x00read": 0, "a.py\x00write": 1, "b.py\x00hidden": 2,
		"a.py\x00Store().read": 3, "a.js\x00read": 4, "a.go\x00Get": 5,
	}
	const start = `{"path":"a.py","function":"read",`
	for i, raw := range []string{
		start + `"args":[{"z":12345678901234567890,"a":[2]}],"kwargs":{"unit":"cm"}}`,
		start + `"args":[],"setup":[{"function":"write","args":[],"kwargs":{"n":2}}]}`,
		start + `"args":[],"prior_args":[[1],[1],[1],[1]]}`,
		start + `"args":[{"day":{"$date":"2028-02-29"}}],"typed":true}`,
		`{"path":"a.go","function":"Get","args":["a"]}`,
		`{"path":"a.js","function":"read","args":[7],"prior_args":[[4],[9]]}`,
		`{"path":"a.py","function":"Store().read","args":[{"args":[]}],"kwargs":{"n":{"$decimal":"1.25"}},"typed":true}`,
	} {
		c, ok := fxCall(raw, allowed)
		if !ok || c.Source != "ai" || i == 0 && !strings.Contains(encode(c), `{"z":12345678901234567890,"a":[2]}`) {
			t.Errorf("case %d incorrectly decoded", i)
		}
	}
	for i, raw := range []string{
		`{"path":"../a.py","function":"read","args":[]}`,
		`{"path":"a.py","function":"hidden","args":[]}`,
		`{"path":"a.js","function":"read","typed":true,"args":[{"$date":"2024-01-01"}]}`,
		`{"path":"a.go","function":"Get","args":[],"kwargs":{"$new":"NewStore"}}`,
		`{"path":"a.py","function":"Store().read","args":[{"args":[],"context":{"function":"load"}}]}`,
		start + `"args":[],"setup":[{"function":"hidden","args":[]}]}`,
		start + `"args":[],"setup":[{"function":"write","args":[]}],"Setup":[]}`,
		start + `"args":[],"setup":[{"path":"a.py","function":"write","args":[]}]}`,
		start + `"args":[],"setup":[{"function":"write","args":[],"ARGS":[1]}]}`,
		start + `"args":[],"setup":[{"function":"write","args":[],"\u0061rgs":[1]}]}`,
		start + `"args":[],"prior_args":[[1],[1],[2],[3],[4]]}`,
		start + `"args":[],"setup":[{"function":"write","args":[]}],"prior_args":[[1]]}`,
		start + `"args":[],"prior_args":[[{"password":"example"}]]}`,
		start + `"args":[],"setup":[{"function":"read","args":["\u0067hp_example"]}]}`,
		start + `"args":[],"step":""}`, start + `"args":[],"source":"ai"}`,
		start + `"args":[],"receiver":null}`, start + `"args":[],"then":[]}`,
		start + `"args":[],"prepare":[]}`, start + `"args":[],"observe":null}`,
		start + `"args":[],"typed":null}`, start + `"args":[],"ArGs":[]}`,
		start + `"args":[]}{}`, start + `"args":["` + strings.Repeat("x", 4096) + `"]}`,
	} {
		if _, ok := fxCall(raw, allowed); ok {
			t.Errorf("accepted prohibited call %d", i)
		}
	}
	for i, bad := range []string{
		`{"$clock":"2024-01-01T12:00:00"}`, `{"$clock":"2024-01-01T12:00:00+24:00"}`, `{"$date":"2025-02-29"}`,
		`{"$decimal":"1e9999999"}`, `{"$bytes":"00f"}`,
		`{"$bytes":"` + hex.EncodeToString([]byte("ghp_example")) + `"}`,
		`{"$iterator":[{"$new":"Item"}]}`, `{"$iterator":[` + strings.Repeat("1,", 32) + `2]}`,
		`{"$date":"2024-01-01","other":1}`, `{"$http":[]}`, `{"$class":"Store"}`,
		`{"$type":"int"}`, `{"$callback":"identity"}`, `{"$subclass":"Item"}`,
		`{"$sqlite":{}}`, `{"$literal":{"$new":"Other"}}`,
	} {
		if _, ok := fxCall(start+`"typed":true,"args":[{"nested":[`+bad+`]}]}`, allowed); ok {
			t.Errorf("accepted prohibited fixture %d", i)
		}
	}
}

func TestFXFixtureAndSequenceReplay(t *testing.T) {
	const src = `seen = []
def put(row, *, cost):
    seen.append((next(iter(row)),cost))
def verify(clock, due, text, numbers):
    return (clock.today() == due and text == b"ok" and seen[0][0] == "z"
            and sum(numbers) + seen[0][1] <= 7)
`
	ctx, base := pythonFixture(t, map[string]string{"a.py": src})
	_, head := pythonFixture(t, map[string]string{"a.py": strings.Replace(src, "<= 7", "< 7", 1)})
	const raw = `{"path":"a.py","function":"verify","typed":true,
"setup":[{"function":"put","args":[{"z":0,"a":1}],"kwargs":{"cost":{"$decimal":"1.0"}}}],
"args":[{"$clock":"2028-02-29T00:00:00Z"},{"$date":"2028-02-29"},{"$bytes":"6f6b"},{"$iterator":[1,2,3]}]}`
	verifyFXPair(t, ctx, [2]string{base, head}, raw, map[string]int{"a.py\x00verify": 0, "a.py\x00put": 1})
}

func TestFXPriorReplay(t *testing.T) {
	const src = `let total=0; export function pay(n){ total+=n; return total<=7; }`
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	base := nodeFixture(t, map[string]string{"bill.mjs": src})
	head := nodeFixture(t, map[string]string{"bill.mjs": strings.Replace(src, "<=7", "<7", 1)})
	verifyFXPair(t, ctx, [2]string{base, head}, `{"path":"bill.mjs","function":"pay","prior_args":[[3],[3]],"args":[1]}`, map[string]int{"bill.mjs\x00pay": 0})
}

func verifyFXPair(t *testing.T, ctx context.Context, roots [2]string, raw string, allowed map[string]int) {
	t.Helper()
	c, ok := fxCall(raw, allowed)
	if !ok {
		t.Fatal("proposal rejected")
	}
	if _, ok := aiCall(raw); ok {
		t.Fatal("plain model admitted extended case")
	}
	target := Target{Path: c.Path, Name: c.Function}
	results, reason := pair(ctx, roots, target, []Input{c.Input})
	if reason != "" || results[0][0].Value != true || results[1][0].Value != false {
		t.Fatal(reason, encode(results))
	}
	_, token, _ := strings.Cut(replay("a", "b", target, c.Input), " --replay ")
	cases, err := readCases(Options{Replay: token}, "replay")
	if err != nil || len(cases) != 1 || inputKey(cases[0].Input) != inputKey(c.Input) {
		t.Fatal("replay changed the input", err)
	}
	check, reason := pair(pairedContext(ctx, 1), roots, target, []Input{cases[0].Input})
	if reason != "" || encode(results) != encode(check) {
		t.Fatal(reason, encode(check))
	}
}
