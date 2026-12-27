package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestIndexFrozen(t *testing.T) {
	row := []byte(`{"id":"test","source":"BugsInPy","control":false}`)
	pin := fmt.Sprintf("%x", sha256.Sum256(row))
	if _, err := loadIndex(row, pin); err != nil {
		t.Fatal(err)
	}
	if _, err := loadIndex(append(row, ' '), pin); err == nil {
		t.Fatal("accepted a modified index")
	}
	for _, bad := range []string{"", string(row) + string(row), `{"id":"x","source":"Control","control":false}`, `{"id":"x","source":"Go"}`} {
		if _, err := loadIndex([]byte(bad), fmt.Sprintf("%x", sha256.Sum256([]byte(bad)))); err == nil {
			t.Fatal("accepted invalid index")
		}
	}
}

func TestScoreSynthetic(t *testing.T) {
	// This stub generates all data in memory. It never runs a real repository.
	positive, control := false, true
	rows := []entry{}
	for _, id := range []string{"hit", "irrelevant", "invalid", "flaky", "reverse", "partial", "excluded", "timeout", "wrong-input"} {
		rows = append(rows, entry{ID: id, Source: "BugsInPy", Control: &positive})
	}
	for _, id := range []string{"clean", "noise", "no-coverage"} {
		rows = append(rows, entry{ID: id, Source: "Control", Control: &control})
	}
	calls := map[string]int{}
	s := evaluate(rows, func(_ context.Context, q request) (response, error) {
		calls[q.ID]++
		base := fmt.Sprintf("%040x", q.ID)
		head := strings.Repeat("b", 40)
		argv := []string{"ci-kit", "prove", "--trust", "--base", base, "--head", head}
		zero, one, two := 0, 1, 2
		token := base64.RawURLEncoding.EncodeToString([]byte(`{"path":"demo.py","function":"inc","args":[1]}`))
		replay := strings.Join(argv, " ") + " --replay " + token
		c := change{"demo.py", "inc", call{Args: []any{json.Number("1")}}, map[string]any{"kind": "return", "value": 2}, map[string]any{"kind": "return", "value": 3}, replay}
		switch q.Task {
		case "verify":
			status := "assertion_failed"
			switch q.ID {
			case "clean", "noise", "no-coverage":
				status = "pass"
			case "excluded":
				status = "import_error"
			}
			return response{Base: base, Head: head, BaseTest: "pass", HeadTest: status}, nil
		case "run":
			r := exampleReport(base, head, "generated", 1, []change{c})
			if calls[q.ID] == 2 {
				if !reflect.DeepEqual(q.Argv, append(argv, "--json")) {
					t.Fatal("incorrect orientation or hidden input leaked")
				}
				switch q.ID {
				case "clean", "no-coverage":
					r = exampleReport(base, head, "generated", 1, []change{})
					if q.ID == "no-coverage" {
						r.Compared = 0
					}
					return response{Exit: &zero, Report: r}, nil
				case "partial", "timeout":
					r.Status = q.ID
					r.Changes = []change{}
					return response{Exit: &two, Report: r}, nil
				case "reverse":
					r.Base, r.Head = head, base
				case "invalid":
					r.Changes[0].Replay += " ; echo invalid"
				case "wrong-input":
					r.Changes[0].Input.Args[0] = json.Number("2")
				}
			} else {
				r.Sources = map[string]int{"replay": 1}
				if !reflect.DeepEqual(q.Argv, append(argv, "--replay", token, "--json")) {
					t.Fatal("replay was not reconstructed safely")
				}
				if q.ID == "flaky" {
					r.Changes[0].After["value"] = 42
				}
			}
			return response{Exit: &one, Report: r}, nil
		case "judge":
			if !reflect.DeepEqual(q.Witness, &c) {
				t.Fatal("wrong witness")
			}
			return response{Relevant: q.ID != "irrelevant"}, nil
		default:
			t.Fatal(q.Task)
			return response{}, nil
		}
	})
	if s.Pass || s.Confirmed != 8 || s.Hits != 1 || s.Misses != 7 || s.Excluded != 1 || s.InvalidReplays != 3 || s.Timeouts != 1 || s.Controls != 3 || s.Noisy != 1 || s.Unresolved != 1 || *s.UpperNoise != 2.0/3 {
		t.Fatalf("%+v", s)
	}
	if calls["excluded"] != 1 || calls["invalid"] != 2 || calls["irrelevant"] != 4 {
		t.Fatal(calls)
	}
	b, err := json.Marshal(s)
	if err != nil || bytes.Contains(b, []byte("demo.py")) || bytes.Contains(b, []byte("irrelevant")) {
		t.Fatal("aggregate leaked case data")
	}
}

func TestGate(t *testing.T) {
	good := summary{Confirmed: 300, Hits: 270, Controls: 100, Noisy: 5, Sources: map[string]int{"BugsInPy": 100, "BugsJS": 100, "Go": 100}}
	good.finish([]int64{1, 119999, 120000})
	if !good.Pass || good.P50 != 119999 || good.P95 != 120000 {
		t.Fatal(good)
	}
	for _, mutate := range []func(*summary){
		func(s *summary) { s.Hits-- },
		func(s *summary) { s.Unresolved++ },
		func(s *summary) { s.Confirmed-- },
		func(s *summary) { s.Sources = map[string]int{"Go": 300} },
		func(s *summary) { s.Controls-- },
		func(s *summary) { s.InfraErrors++ },
	} {
		bad := good
		mutate(&bad)
		bad.finish([]int64{1})
		if bad.Pass {
			t.Fatal(bad)
		}
	}
	good.finish([]int64{119999, 120000})
	if good.Pass {
		t.Fatal("accepted a two-minute median")
	}
}

func TestImagesIsolated(t *testing.T) {
	p := pair{Public: "sha256:" + strings.Repeat("a", 64), Oracle: "sha256:" + strings.Repeat("b", 64)}
	rows := []entry{{ID: "private-id"}}
	data, _ := json.Marshal(map[string]pair{"private-id": p})
	if _, err := dockerRunner(rows, data, fmt.Sprintf("%x", sha256.Sum256(data))); err != nil {
		t.Fatal(err)
	}
	if _, err := dockerRunner(rows, data, "untrusted"); err == nil {
		t.Fatal("image pin ignored")
	}
	bad, _ := json.Marshal(map[string]pair{"private-id": {Public: p.Oracle, Oracle: p.Oracle}})
	if _, err := dockerRunner(rows, bad, fmt.Sprintf("%x", sha256.Sum256(bad))); err == nil {
		t.Fatal("oracle image exposed to subject")
	}
	for _, task := range []string{"verify", "run", "judge"} {
		args, in, err := containerArgs(p, request{Task: task, ID: "private-id", Argv: []string{"ci-kit", "prove", "--trust"}, Witness: &change{Function: "private-name"}})
		str := strings.Join(args, " ")
		if err != nil || !strings.Contains(str, "--network=none") || !strings.Contains(str, "--pull=never") || strings.Contains(str, "private-") || strings.Contains(str, p.Public) != (task == "run") || strings.Contains(str, p.Oracle) == (task == "run") || (len(in) > 0) != (task == "judge") {
			t.Fatalf("%s: %v", task, err)
		}
	}
}

// Replace PATH entirely so a real Docker executable cannot run in this test.
func TestDockerProtocol(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses a POSIX shell stub")
	}
	base, head := strings.Repeat("1", 40), strings.Repeat("2", 40)
	token := base64.RawURLEncoding.EncodeToString([]byte(`{"path":"inc.py","function":"inc","args":[0]}`))
	replay := "ci-kit prove --trust --base " + base + " --head " + head + " --replay " + token
	mock := fmt.Sprintf(`#!/bin/sh
case "$*" in
  *"/opt/verify")
    printf '%%s' '{"base":"%s","head":"%s","base_test":"pass","head_test":"assertion_failed"}' ;;
  *"/opt/ci-kit prove --trust --base %s --head %s "*"--json")
    case "$*" in *"--replay "*) source=replay ;; *) source=generated ;; esac
    printf '%%s' '{"command":"prove","base":"%s","head":"%s","status":"changed","compared":1,"targets":1,"exercised":1,"coverage":[{"path":"inc.py","function":"inc","compared":1,"inputs":1,"changes":1}],"sources":{"'"$source"'":1},"changes":[{"path":"inc.py","function":"inc","input":{"args":[0],"source":"generated"},"before":{"kind":"return","value":1},"after":{"kind":"return","value":0},"replay":"%s"}]}'
    exit 1 ;;
  *"/opt/judge")
    read -r line
    case "$line" in
      *'"function":"inc"'*) printf '%%s' '{"relevant":true}' ;;
      *) exit 3 ;;
    esac ;;
  *) exit 3 ;;
esac
`, base, head, base, head, base, head, replay)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "docker"), []byte(mock), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	negative := false
	rows := []entry{{ID: "case", Source: "BugsInPy", Control: &negative}}
	b, _ := json.Marshal(map[string]pair{"case": {Public: "sha256:" + strings.Repeat("a", 64), Oracle: "sha256:" + strings.Repeat("b", 64)}})
	driver, err := dockerRunner(rows, b, fmt.Sprintf("%x", sha256.Sum256(b)))
	if err != nil {
		t.Fatal(err)
	}
	s := evaluate(rows, driver)
	if s.Confirmed != 1 || s.Hits != 1 || s.Pass || s.InfraErrors != 0 {
		t.Fatalf("%+v", s)
	}
}

func TestCheckedReplayIncludesSetup(t *testing.T) {
	argv := []string{"ci-kit", "prove", "--trust"}
	token := base64.RawURLEncoding.EncodeToString([]byte(`{"path":"cart.py","function":"total","args":[],"setup":[{"function":"add","args":[10]}]}`))
	c := change{Path: "cart.py", Function: "total", Replay: strings.Join(argv, " ") + " --replay " + token, Before: map[string]any{"kind": "return", "value": 10}, After: map[string]any{"kind": "return", "value": 20}, Input: call{Args: []any{}}}
	if _, ok := checkedReplay(argv, c); ok {
		t.Fatal("accepted undisclosed setup")
	}
	c.Input.Setup = []setupCall{{Function: "add", Args: []any{json.Number("10")}}}
	if _, ok := checkedReplay(argv, c); !ok {
		t.Fatal("rejected identical setup")
	}
	c.Input.Setup[0].Function = "remove"
	if _, ok := checkedReplay(argv, c); ok {
		t.Fatal("accepted a different setup")
	}
}

func TestAssistedSelectionBudget(t *testing.T) {
	control := true
	base, head := strings.Repeat("a", 40), strings.Repeat("b", 40)
	for _, ms := range []int64{4000, 120000} {
		calls := 0
		inputs := []entry{{ID: "private", Source: "Control", Control: &control, SelectionMS: &ms}}
		result := evaluate(inputs, func(_ context.Context, r request) (response, error) {
			if r.Task == "verify" {
				return response{Base: base, Head: head, BaseTest: "pass", HeadTest: "pass"}, nil
			}
			calls++
			if r.Task != "run" || !strings.HasSuffix(strings.Join(r.Argv, " "), " --chosen /opt/choices.jsonl --json") {
				t.Fatal(r)
			}
			zero := 0
			return response{Exit: &zero, Report: exampleReport(base, head, "chosen", 1, []change{})}, nil
		})
		if result.InputPolicy != "default+chosen" || result.P50 < ms {
			t.Fatal(result)
		}
		if ms == 4000 && (calls != 1 || result.Unresolved != 0) {
			t.Fatal(result)
		}
		if ms == 120000 && (calls != 0 || result.Timeouts != 1 || result.Unresolved != 1) {
			t.Fatal(result)
		}
	}
	for _, s := range []string{
		`{"id":"a","source":"BugsJS","control":false,"selection_ms":0}`,
		`{"id":"a","source":"BugsJS","control":false,"selection_ms":150}{"id":"b","source":"Control","control":true}`,
	} {
		b := []byte(s)
		if _, err := loadIndex(b, fmt.Sprintf("%x", sha256.Sum256(b))); err == nil {
			t.Fatal("accepted invalid timing policy")
		}
	}
}

func TestGoFixCutoff(t *testing.T) {
	now := time.Date(2027, time.January, 5, 0, 0, 0, 0, time.UTC)
	for _, s := range []string{"", "2026-12-31T23:59:59Z", "2027-01-01T00:15:00+01:00", "2027-03-01T00:00:00Z"} {
		if eligibleGoFix(s, now) {
			t.Error("ineligible time accepted", s)
		}
	}
	if !eligibleGoFix("2027-01-01T00:00:00Z", now) {
		t.Error("cutoff should be inclusive")
	}
}

func TestTypedReplayChecksEveryOperation(t *testing.T) {
	argv := []string{"ci-kit", "prove", "--trust"}
	token := base64.RawURLEncoding.EncodeToString([]byte(`{"path":"m.py","function":"Order.build","args":[],"typed":true,"prepare":[{"property":"taxable"}],"then":[{"function":"total","args":[{"$decimal":"10"}]}]}`))
	c := change{Path: "m.py", Function: "Order.build", Replay: strings.Join(argv, " ") + " --replay " + token, Before: map[string]any{"kind": "return", "value": 10}, After: map[string]any{"kind": "return", "value": 20}, Input: call{Args: []any{}, Typed: true}}
	if _, ok := checkedReplay(argv, c); ok {
		t.Fatal("undisclosed operation")
	}
	c.Input.Then = []map[string]any{{"function": "total", "args": []any{map[string]any{"$decimal": "10"}}}}
	if _, ok := checkedReplay(argv, c); ok {
		t.Fatal("undisclosed receiver configuration")
	}
	c.Input.Prepare = []map[string]any{{"property": "taxable"}}
	if _, ok := checkedReplay(argv, c); !ok {
		t.Fatal("identical call rejected")
	}
	c.Input.Typed = false
	if _, ok := checkedReplay(argv, c); ok {
		t.Fatal("undisclosed fixture semantics")
	}
	c.Input.Typed = true
	c.Input.Then[0]["function"] = "subtotal"
	if _, ok := checkedReplay(argv, c); ok {
		t.Fatal("different follow-up")
	}
}

func TestJudgePreservesInputOrder(t *testing.T) {
	argv := []string{"ci-kit", "prove", "--trust"}
	original := `{"args":[{"z":1,"a":2}],"source":"chosen"}`
	c := change{Path: "m.py", Function: "first", Before: map[string]any{"kind": "return", "value": "z"}, After: map[string]any{"kind": "return", "value": "a"}}
	if err := decode([]byte(original), &c.Input); err != nil {
		t.Fatal(err)
	}
	replay := func(arg string) string {
		token := base64.RawURLEncoding.EncodeToString([]byte(`{"path":"m.py","function":"first","args":[` + arg + `]}`))
		return strings.Join(argv, " ") + " --replay " + token
	}
	c.Replay = replay(`{"a":2,"z":1}`)
	if _, ok := checkedReplay(argv, c); ok {
		t.Fatal("accepted reordered call")
	}
	c.Replay = replay(`{"z":1,"a":2}`)
	if _, ok := checkedReplay(argv, c); !ok {
		t.Fatal("rejected correct call")
	}
	_, wire, err := containerArgs(pair{}, request{Task: "judge", Witness: &c})
	if err != nil || !bytes.Contains(wire, []byte(`"args":[{"z":1,"a":2}]`)) || bytes.Contains(wire, []byte("chosen")) {
		t.Fatal("lost ordered call in judge input", err)
	}
}

func TestFrozenModelPolicy(t *testing.T) {
	const valid = `{"id":"a","source":"Control","control":true,"selection_ms":1850,"ai_rounds":1}`
	parse := func(s string) ([]entry, error) {
		return loadIndex([]byte(s), fmt.Sprintf("%x", sha256.Sum256([]byte(s))))
	}
	for _, bad := range []string{
		strings.Replace(valid, `"selection_ms":1850,`, "", 1),
		strings.Replace(valid, `"ai_rounds":1`, `"ai_rounds":4`, 1),
		valid + `{"id":"b","control":true,"source":"Control","selection_ms":1}`,
		valid + `{"id":"b","control":true,"source":"Control","selection_ms":1,"ai_rounds":2}`,
	} {
		if _, err := parse(bad); err == nil {
			t.Fatal("accepted mixed or invalid input policy")
		}
	}
	rows, err := parse(valid)
	if err != nil {
		t.Fatal(err)
	}
	for _, status := range []string{"complete", "no_eligible_targets", "provider_failed"} {
		s := evaluate(rows, func(ctx context.Context, q request) (response, error) {
			base, head := strings.Repeat("c", 40), strings.Repeat("f", 40)
			if q.Task == "verify" {
				return response{Base: base, Head: head, BaseTest: "pass", HeadTest: "pass"}, nil
			}
			if !strings.HasSuffix(strings.Join(q.Argv, " "), " --ai --llm claude-cli --ai-rounds 1 --json") {
				t.Fatal(q)
			}
			if d, ok := ctx.Deadline(); !ok || time.Until(d) > budget-1850*time.Millisecond {
				t.Fatal("uncharged model selection")
			}
			a := &selectionReport{Provider: "claude-cli", Status: status}
			if status == "complete" {
				if err := json.Unmarshal([]byte(`{"rounds":[{"compared":1}]}`), a); err != nil {
					t.Fatal(err)
				}
			}
			zero := 0
			r := exampleReport(base, head, "generated", 1, []change{})
			if status == "complete" {
				r.Sources = map[string]int{"ai": 1}
			}
			r.AI = a
			return response{Exit: &zero, Report: r}, nil
		})
		if s.InputPolicy != "default+frozen-model" || s.AIRounds != 1 || (s.AIExercised == 1) != (status == "complete") || (s.Unresolved == 0) != (status == "complete") || (s.InfraErrors > 0) != (status == "provider_failed") {
			t.Fatal(s)
		}
	}
}

func TestContradictoryReportsCannotLowerLatency(t *testing.T) {
	control := true
	base, head := strings.Repeat("a", 40), strings.Repeat("b", 40)
	for _, tc := range []struct {
		status        string
		exit, changes int
	}{
		{"changed", 1, 0},
		{"unchanged", 2, 0},
		{"unchanged", 0, 1},
		{"changed", 0, 1},
		{"changed", 1, 2},
	} {
		s := evaluate([]entry{{ID: "test", Source: "Control", Control: &control}}, func(_ context.Context, q request) (response, error) {
			if q.Task == "verify" {
				return response{Base: base, Head: head, BaseTest: "pass", HeadTest: "pass"}, nil
			}
			return response{Exit: &tc.exit, Report: report{Command: "prove", Base: base, Head: head, Compared: 1, Status: tc.status, Changes: make([]change, tc.changes)}}, nil
		})
		if s.P50 != 120000 || s.Unresolved+s.Noisy != 1 || (s.Noisy == 1) != (tc.exit == 1 || tc.changes > 0) {
			t.Fatal(tc, s)
		}
	}
}
