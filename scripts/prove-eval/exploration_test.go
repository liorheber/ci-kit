package main

import (
	"context"
	"crypto/sha256"
	"fmt"
	"strings"
	"testing"
)

func TestExplorationPolicy(t *testing.T) {
	const first = `{"id":"a","source":"Control","control":true,"explore":true}`
	const other = `{"id":"b","source":"BugsJS","control":false}`
	load := func(data string) ([]entry, error) {
		return loadIndex([]byte(data), fmt.Sprintf("%x", sha256.Sum256([]byte(data))))
	}
	if _, err := load(first + "\n" + other); err == nil {
		t.Fatal("mixed policy accepted")
	}
	rows, err := load(first)
	if err != nil {
		t.Fatal(err)
	}
	base, head := strings.Repeat("a", 40), strings.Repeat("b", 40)
	for _, stats := range []*exploration{nil, {3, 2, 0}, {3, 2, 1}, {3, 3, 0}, {129, 1, 0}, {1, 2, 0}, {3, -1, 0}} {
		s := evaluate(rows, func(_ context.Context, r request) (response, error) {
			if r.Task == "verify" {
				return response{Base: base, Head: head, BaseTest: "pass", HeadTest: "pass"}, nil
			}
			if strings.Join(r.Argv, " ") != "ci-kit prove --trust --base "+base+" --head "+head+" --explore --json" {
				t.Fatal(r)
			}
			zero := 0
			result := exampleReport(base, head, "generated", 4, []change{})
			result.Sources = map[string]int{"generated": 2, "test": 2}
			result.Exploration = stats
			return response{Exit: &zero, Report: result}, nil
		})
		if s.InputPolicy != "default+explore" || s.Exploration == nil {
			t.Fatal(s)
		}
		if stats != nil && *stats == (exploration{3, 2, 0}) {
			if *s.Exploration != *stats || s.InfraErrors != 0 || s.Unresolved != 0 {
				t.Fatal(s)
			}
		} else if s.InfraErrors != 1 || s.Unresolved != 1 || s.P50 != 120000 {
			t.Fatal(s)
		}
	}
}
