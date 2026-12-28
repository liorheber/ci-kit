package prove

import (
	"context"
	"strings"
	"testing"
)

func TestConfigureAIArgsLocally(t *testing.T) {
	p := prepareAI([]aiExcerpt{{Path: "test.py", Head: []string{"Cart.apply"}}})
	p.register(Target{Path: "test.py", Name: "Cart.apply"}, 0)
	setup := Input{Source: "generated", Prepare: []Operation{{Property: "open"}}, Then: []Operation{{Property: "total"}}}
	p.remember(0, []Input{setup, setup, {Source: "recorded", Prepare: []Operation{{Property: "private"}}}})
	r := Report{Coverage: []Coverage{{Path: "test.py", Function: "Cart.apply"}}}
	run := comparison{ctx: context.Background(), Report: &r, options: Options{MaxInputs: 2}}
	in := Input{Source: "ai", Args: []any{47}}
	stats := AIRound{}
	got := run.configuredCalls(p, 0, []Input{in}, &stats)
	if len(got) != 2 || len(got[0].Prepare) > 0 || len(got[1].Then) != 1 || stats.Configured != 1 || got[1].Prepare[0].Property != "open" {
		t.Fatal(encode(got), stats)
	}
	if got := run.configuredCalls(p, 0, []Input{in}, &stats); len(got) != 1 {
		t.Fatal("duplicate admitted")
	}
	req, _ := run.request(p, 2)
	if strings.Contains(encode(req), "open") || strings.Contains(encode(req), "private") {
		t.Fatal("leaked receiver setup")
	}
	c := Coverage{Path: "writer.go", Function: "Writer.Write"}
	writer := Input{Kwargs: map[string]any{"$writer": "NewWriter"}}
	if _, ok := configureProposal(c, writer, Input{Args: []any{map[string]any{"foo": 1}, "hi"}}); ok {
		t.Fatal("dropped receiver arguments")
	}
	gotWriter, ok := configureProposal(c, writer, Input{Args: []any{map[string]any{}, "hi"}})
	if !ok || encode(gotWriter.Args) != `["hi"]` || gotWriter.Kwargs["$writer"] != "NewWriter" {
		t.Fatal(gotWriter)
	}
}

func TestGoLocalConstructorVariant(t *testing.T) {
	p := prepareAI(nil)
	p.seen[0] = map[string]bool{}
	setup := Input{Source: "generated", Args: []any{[]any{17}, 4}, Kwargs: map[string]any{"$new": "NewBox", "$observe": "Count"}}
	p.remember(0, []Input{setup})
	c := Coverage{Path: "box.go", Function: "Box.Add"}
	proposed := Input{Source: "ai", Args: []any{map[string]any{}, 79}}
	got, ok := configureProposal(c, p.setups[0][0], proposed)
	if !ok || encode(got.Args) != "[[17],79]" || got.Kwargs["$observe"] != "Count" || encode(proposed.Args) != "[{},79]" {
		t.Fatal(got)
	}
	proposed.Args[0] = map[string]any{"Count": 5}
	if _, ok = configureProposal(c, p.setups[0][0], proposed); ok {
		t.Fatal("overwrote a nonempty receiver")
	}
}
