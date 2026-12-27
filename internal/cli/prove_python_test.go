package cli

import (
	"os/exec"
	"reflect"
	"strings"
	"testing"

	"github.com/liorheber/ci-kit/internal/exitcode"
)

func TestProveTypedPublicOperations(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("no python3")
	}
	src := `class Plan:
    def __init__(self, start): self.start = start
    def apply(self, amount): return amount * self.rate if self.start.year == 2024 else 0
class Box:
    def __init__(self, v): self.value = v

def quote(cls, start, value):
    assert cls is int
    return Box(value.apply(3) + start.day + 2)
def lazy():
    return map(lambda v: v+2, [8, 9])
def unbounded():
    import itertools
    return itertools.count()
`
	dir := proveRepo(t, "shop.py", src, strings.NewReplacer("+ 2", "+ 4", "v+2", "v+4").Replace(src)+"def added(): return 7\n")
	write(t, dir, "chosen.jsonl", `{"function":"quote","path":"shop.py","typed":true,"args":[{"$type":"int"},{"$date":"2024-01-02"},{"$new":{"$subclass":"Plan","fields":{"rate":7}},"args":[{"$datetime":"2024-02-10T00:00:00Z"}]}],"then":[{"property":"value"}]}
{"function":"lazy","path":"shop.py","args":[]}
{"function":"added","path":"shop.py","args":[]}
{"function":"unbounded","path":"shop.py","args":[]}
{"function":"quote","path":"shop.py","typed":true,"args":[{"$type":"_private"}]}
`)
	r := proveResult(t, dir, exitcode.Findings, "--trust", "--base", "HEAD^", "--chosen", "chosen.jsonl", "--recorded-only")
	if len(r.Changes) != 3 || len(r.Skipped) != 3 || len(r.LineCoverage) != 1 || !reflect.DeepEqual(r.LineCoverage[0].Base, []int{9, 11}) {
		t.Fatal(r)
	}
	for _, c := range r.Changes {
		if c.Function == "quote" && (c.Before.Value != float64(25) || c.After.Value != float64(27)) {
			t.Fatal(c)
		}
		if c.Function == "added" && (c.Before.Kind != "missing" || c.After.Value != float64(7)) {
			t.Fatal(c)
		}
		again := proveResult(t, dir, exitcode.Findings, strings.Fields(c.Replay)[2:]...)
		if len(again.Changes) != 1 || !reflect.DeepEqual(again.Changes[0].Before, c.Before) || !reflect.DeepEqual(again.Changes[0].After, c.After) || again.Changes[0].Replay != c.Replay {
			t.Fatal(again)
		}
	}
}

func TestProveTypedSetupAndMethodChain(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("no python3")
	}
	src := `class Account:
    def __init__(self, initial): self.amount = initial
    def add(self, n): self.amount += n
    def result(self): return self
    def scale(self, factor): return self.amount * factor + 1
`
	dir := proveRepo(t, "price.py", src, strings.Replace(src, "+ 1", "+ 2", 1))
	write(t, dir, "chosen.jsonl", `{"path":"price.py","function":"Account().result","typed":true,"setup":[{"function":"Account().add","args":[{"args":[{"$decimal":"0.10"}]},3]}],"args":[{"args":[{"$decimal":"0.10"}]}],"then":[{"function":"scale","args":[{"$decimal":"2"}]}]}`)
	r := proveResult(t, dir, exitcode.Findings, "--trust", "--base", "HEAD^", "--chosen", "chosen.jsonl", "--recorded-only")
	if got := r.Changes[0].Before.Value.(map[string]any)["$decimal"]; got != "7.20" {
		t.Fatal(r)
	}
	again := proveResult(t, dir, exitcode.Findings, strings.Fields(r.Changes[0].Replay)[2:]...)
	if !reflect.DeepEqual(again.Changes[0].After, r.Changes[0].After) {
		t.Fatal(again)
	}
}

func TestProveOpaqueDoesNotMaskMutation(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("no python3")
	}
	src := `class Widget:
    def emit(self, out):
        out.append("old")
def update(obj, out):
    obj.emit(out)
def identity(obj):
    return 1
`
	dir := proveRepo(t, "m.py", src, strings.Replace(src, "old", "new", 1))
	write(t, dir, "chosen.jsonl", `{"path":"m.py","function":"update","typed":true,"args":[{"$new":"Widget"},[]]}
{"path":"m.py","function":"Widget","args":[],"then":[{"function":"emit","args":[[]]}]}
`)
	r := proveResult(t, dir, exitcode.Findings, "--trust", "--base", "HEAD^", "--chosen", "chosen.jsonl", "--recorded-only")
	if len(r.Changes) != 2 || len(r.Skipped) != 1 || r.Skipped[0].Reason != "opaque_argument_state" {
		t.Fatal(r)
	}
	write(t, dir, "chosen.jsonl", `{"path":"m.py","function":"identity","typed":true,"args":[{"$new":"Widget"}]}`)
	r = proveResult(t, dir, exitcode.Error, "--trust", "--base", "HEAD^", "--chosen", "chosen.jsonl", "--recorded-only")
	if r.Status != "partial" || r.Compared != 1 {
		t.Fatal(r)
	}
}

func TestProveEnumAndClassInputs(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("no python3")
	}
	src := `def describe(cls, member, config):
    if not isinstance(member, cls): raise ValueError
    return config.Options.prefix + member.value
`
	dir := proveRepo(t, "m.py", src, strings.Replace(src, "member.value", "member.name", 1))
	write(t, dir, "chosen.jsonl", `{"path":"m.py","function":"describe","typed":true,"args":[{"$enum":"Mode","members":{"ONE":"first"}},{"$enum":"Mode","members":{"ONE":"first"},"member":"ONE"},{"$class":"Plan","fields":{"Options":{"$class":"Opts","fields":{"prefix":"pick-"}}}}]}
`)
	r := proveResult(t, dir, exitcode.Findings, "--trust", "--base", "HEAD^", "--chosen", "chosen.jsonl", "--recorded-only")
	if r.Changes[0].Before.Value != "pick-first" || r.Changes[0].After.Value != "pick-ONE" {
		t.Fatal(r)
	}
}

func TestProveAutoTypedDomain(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("no python3")
	}
	src := `from datetime import date
def check(d: date):
    return d.month == 2 and d.day >= 29
def supported(cls):
    return issubclass(cls, (int, bytes))
`
	dir := proveRepo(t, "calendar_rules.py", src, strings.NewReplacer(">= 29", "> 29", "int, bytes", "int, str").Replace(src))
	r := proveResult(t, dir, exitcode.Findings, "--trust", "--base", "HEAD^")
	seen := map[string]bool{}
	for _, c := range r.Changes {
		if c.Input.Typed && c.Input.Source == "generated" {
			seen[c.Function] = true
		}
	}
	if !seen["check"] || !seen["supported"] {
		t.Fatal(r)
	}
}

func TestProveConfiguredReceiver(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("no python3")
	}
	src := `class Plan:
    def __init__(self, name): self.name = name
    def charge(self, n):
        return self.name if n >= self.Options.limit else None
`
	dir := proveRepo(t, "plans.py", src, strings.Replace(src, ">=", ">", 1))
	write(t, dir, "chosen.jsonl", `{"path":"plans.py","function":"charge","args":[3],"typed":true,"receiver":{"$new":{"$subclass":"Plan","fields":{"Options":{"$class":"Config","fields":{"limit":3}}}},"args":["small"]}}
{"path":"plans.py","function":"charge","args":[3],"typed":true,"receiver":{"$new":{"$subclass":"Plan","fields":{"Options":{"$class":"Config","fields":{"limit":4}}}},"args":["small"]}}
`)
	r := proveResult(t, dir, exitcode.Findings, "--trust", "--base", "HEAD^", "--chosen", "chosen.jsonl", "--recorded-only")
	if r.Compared != 2 || len(r.Changes) != 1 || r.Changes[0].Before.Value != "small" || r.Changes[0].After.Value != nil {
		t.Fatal(r)
	}
	again := proveResult(t, dir, exitcode.Findings, strings.Fields(r.Changes[0].Replay)[2:]...)
	if !reflect.DeepEqual(r.Changes[0].Input.Receiver, again.Changes[0].Input.Receiver) {
		t.Fatal(again)
	}
}

func TestProvePreflightInputs(t *testing.T) {
	dir := proveRepo(t, "service.py", "raise AssertionError()\ndef fee(n): return 3\n", "raise AssertionError()\ndef fee(n): return 4\ndef add(n): return n\n")
	write(t, dir, "choice.jsonl", `{"path":"service.py","function":"fe","args":["private"]}
{"path":"service.py","function":"fee","args":[1],"setup":[{"function":"add","args":[3]}]}
{"path":"service.py","function":"fee","args":[2]}
{"path":"missing.py","function":"fee","args":[3]}
`)
	r := proveResult(t, dir, exitcode.OK, "--dry-run", "--base", "HEAD^", "--chosen", "choice.jsonl")
	checks := r.InputChecks
	if len(checks) != 4 || checks[0].Head != "name_unseen" || checks[1].Base != "name_seen" || checks[1].Calls != 2 || checks[2].Base != "name_unseen" || checks[2].Head != "name_seen" || checks[3].Head != "missing_path" || r.Compared != 0 {
		t.Fatal(checks)
	}
}
