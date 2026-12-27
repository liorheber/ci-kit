package prove

import (
	"encoding/json"
	"testing"
)

func TestMentionRequiresIndependentEvidence(t *testing.T) {
	tt := Target{Name: "fee"}
	input := Input{Args: []any{"fee"}, Kwargs: map[string]any{"amount": json.Number("5"), "$new": "NewFee"}}
	before := Outcome{Kind: "return", Value: json.Number("12")}
	after := Outcome{Kind: "return", Value: json.Number("20")}
	m, ev := mention("", tt, input, before, after)
	if m != nil || ev != "" {
		t.Fatal("no description")
	}
	for _, line := range []string{"fee", "fee\n5", "fee 5.2", "fee -5", "fee 1.5", "fee 2,500", "fee 1,012", "fee 120", "fee 5e2", "fee .5", "fee NewFee", "$fee(5)", "éfee(5)", "fee加(20)", "feé(12)", "feefee(5)"} {
		m, ev := mention(line, tt, input, before, after)
		if m == nil || *m || ev != "" {
			t.Errorf("unexpected match %q", line)
		}
	}
	for _, line := range []string{"fee(amount=5)", "fee(5,7)", "fee(2,5)", "fee is $5", "fee 5.2 and 5", "fee now returns 20.", "fee(12)", "fee('fee')", "5 is the new fee"} {
		m, ev := mention("Notes\n  "+line+"  \nend", tt, input, before, after)
		if m == nil || !*m || ev != line {
			t.Errorf("missed %q", line)
		}
	}
}

func TestMentionSeparatorsRequireQuotes(t *testing.T) {
	for _, arg := range []string{"", " ", "\t", "-", ".", "!", "—", "　"} {
		target := Target{Name: "fee"}
		in := Input{Args: []any{arg}}
		matched, _ := mention("- fee updated.\n  fee "+arg+" details", target, in, Outcome{}, Outcome{})
		if matched == nil || *matched {
			t.Errorf("separator matched %q", arg)
		}
		for _, quoted := range []string{encode(arg), "'" + arg + "'"} {
			line := "fee(" + quoted + ")"
			matched, evidence := mention(line, target, in, Outcome{}, Outcome{})
			if matched == nil || !*matched || evidence != line {
				t.Errorf("missed quoted argument %q", line)
			}
		}
	}
}
