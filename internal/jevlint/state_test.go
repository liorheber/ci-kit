package jevlint

import (
	"strings"
	"testing"

	"github.com/liorheber/ci-kit/internal/diffparse"
	"github.com/liorheber/ci-kit/internal/gitx"
)

func TestBuildStateTruncatesLargeDiff(t *testing.T) {
	var hunks []diffparse.Hunk
	var lines []diffparse.Line
	for i := 0; i < 4000; i++ {
		lines = append(lines, diffparse.Line{Kind: diffparse.KindAdd, Text: strings.Repeat("x", 40), NewLine: i + 1})
	}
	hunks = append(hunks, diffparse.Hunk{Lines: lines})
	state := BuildState(
		[]gitx.ChangedFile{{Path: "big.go", Status: gitx.StatusModified}},
		[]diffparse.FileDiff{{Path: "big.go", Hunks: hunks}},
	)
	if !state.Truncated {
		t.Fatal("expected truncated state")
	}
}
