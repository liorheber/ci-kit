package jevlint

import (
	"encoding/json"
	"fmt"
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
	encoded, err := json.Marshal(state)
	if err != nil {
		t.Fatal(err)
	}
	if len(encoded) > maxStateChars {
		t.Fatalf("encoded state len=%d exceeds maxStateChars=%d", len(encoded), maxStateChars)
	}
	if len(state.Hunks) != 1 || len(state.Hunks[0].Added) == 0 {
		t.Fatalf("expected trimmed single hunk with added lines, got %#v", state.Hunks)
	}
}

func TestBuildStateExactMaxStateCharsBoundary(t *testing.T) {
	files := []gitx.ChangedFile{{Path: "exact.go", Status: gitx.StatusModified}}
	probe := BuildState(files, []diffparse.FileDiff{{
		Path:  "exact.go",
		Hunks: []diffparse.Hunk{{Lines: []diffparse.Line{{Kind: diffparse.KindAdd, Text: "", NewLine: 1}}}},
	}})
	probeEncoded, err := json.Marshal(probe)
	if err != nil {
		t.Fatal(err)
	}
	exactTextLen := maxStateChars - len(probeEncoded)
	if exactTextLen <= 0 {
		t.Fatalf("unexpected probe len %d", len(probeEncoded))
	}

	exactState := BuildState(files, []diffparse.FileDiff{{
		Path:  "exact.go",
		Hunks: []diffparse.Hunk{{Lines: []diffparse.Line{{Kind: diffparse.KindAdd, Text: strings.Repeat("a", exactTextLen), NewLine: 1}}}},
	}})
	exactEncoded, err := json.Marshal(exactState)
	if err != nil {
		t.Fatal(err)
	}
	if len(exactEncoded) != maxStateChars {
		t.Fatalf("expected exact len=%d, got %d", maxStateChars, len(exactEncoded))
	}
	if exactState.Truncated {
		t.Fatal("expected Truncated=false at exact maxStateChars boundary")
	}

	overState := BuildState(files, []diffparse.FileDiff{{
		Path:  "exact.go",
		Hunks: []diffparse.Hunk{{Lines: []diffparse.Line{{Kind: diffparse.KindAdd, Text: strings.Repeat("a", exactTextLen+1), NewLine: 1}}}},
	}})
	overEncoded, err := json.Marshal(overState)
	if err != nil {
		t.Fatal(err)
	}
	if !overState.Truncated {
		t.Fatal("expected Truncated=true when exceeding maxStateChars by 1 byte")
	}
	if len(overEncoded) > maxStateChars {
		t.Fatalf("encoded len=%d exceeds maxStateChars=%d", len(overEncoded), maxStateChars)
	}
}

func TestBuildStateMultiHunkTruncation(t *testing.T) {
	files, diffs := makeLargeDiffFixture(200, 100, 50)
	state := BuildState(files, diffs)
	if !state.Truncated {
		t.Fatal("expected truncated state for multi-hunk diff")
	}
	encoded, err := json.Marshal(state)
	if err != nil {
		t.Fatal(err)
	}
	if len(encoded) > maxStateChars {
		t.Fatalf("encoded len=%d exceeds maxStateChars=%d", len(encoded), maxStateChars)
	}
	if len(state.Hunks) == 0 || len(state.Hunks) >= len(diffs) {
		t.Fatalf("expected partial hunks (0 < n < %d), got %d", len(diffs), len(state.Hunks))
	}
	for i := 0; i < len(state.Hunks)-1; i++ {
		if state.Hunks[i].Path != diffs[i].Path {
			t.Fatalf("hunk %d path=%q, want %q", i, state.Hunks[i].Path, diffs[i].Path)
		}
		if len(state.Hunks[i].Added)+len(state.Hunks[i].Removed) != 100 {
			t.Fatalf("expected non-boundary hunk %d to be preserved intact, got %d lines", i, len(state.Hunks[i].Added)+len(state.Hunks[i].Removed))
		}
	}
	last := state.Hunks[len(state.Hunks)-1]
	if len(last.Added) == 0 && len(last.Removed) == 0 {
		t.Fatalf("expected boundary hunk to contain at least one line or be dropped")
	}
}

func TestBuildStateEscapedCharactersStayWithinBudget(t *testing.T) {
	// Each "<>&\"\\" expands significantly in encoding/json (e.g. < -> \u003c).
	escapedLine := strings.Repeat(`<>&"\`+"\t", 10)
	var lines []diffparse.Line
	for i := 0; i < 600; i++ {
		kind := diffparse.KindAdd
		if i%2 == 1 {
			kind = diffparse.KindDel
		}
		lines = append(lines, diffparse.Line{Kind: kind, Text: escapedLine, NewLine: i + 1})
	}
	state := BuildState(
		[]gitx.ChangedFile{{Path: `pkg/<escaped>&"file".go`, Status: gitx.StatusModified}},
		[]diffparse.FileDiff{{Path: `pkg/<escaped>&"file".go`, Hunks: []diffparse.Hunk{{Lines: lines}}}},
	)
	if !state.Truncated {
		t.Fatal("expected truncated state for heavily escaped diff")
	}
	encoded, err := json.Marshal(state)
	if err != nil {
		t.Fatal(err)
	}
	if len(encoded) > maxStateChars {
		t.Fatalf("escaped JSON len=%d exceeds maxStateChars=%d", len(encoded), maxStateChars)
	}
	if len(state.Hunks) != 1 || len(state.Hunks[0].Added) == 0 || len(state.Hunks[0].Removed) == 0 {
		t.Fatalf("expected boundary hunk with both added and removed lines, got %#v", state.Hunks)
	}
}

func TestBuildStateOversizedFilesList(t *testing.T) {
	var files []gitx.ChangedFile
	for i := 0; i < 2000; i++ {
		files = append(files, gitx.ChangedFile{
			Path:   fmt.Sprintf("very/long/nested/directory/path/number_%04d/component_file.go", i),
			Status: gitx.StatusModified,
		})
	}

	emptyDiffsState := BuildState(files, nil)
	if emptyDiffsState.Truncated {
		t.Fatal("expected Truncated=false when diffs is empty even if files exceeds maxStateChars")
	}
	if len(emptyDiffsState.Hunks) != 0 {
		t.Fatalf("expected empty hunks, got %d", len(emptyDiffsState.Hunks))
	}

	withDiffsState := BuildState(files, []diffparse.FileDiff{{
		Path:  files[0].Path,
		Hunks: []diffparse.Hunk{{Lines: []diffparse.Line{{Kind: diffparse.KindAdd, Text: "line", NewLine: 1}}}},
	}})
	if !withDiffsState.Truncated {
		t.Fatal("expected Truncated=true when files exceeds maxStateChars and diffs is non-empty")
	}
	if len(withDiffsState.Hunks) != 0 {
		t.Fatalf("expected empty hunks when files exceeds maxStateChars, got %d", len(withDiffsState.Hunks))
	}
}

func makeLargeDiffFixture(numFiles, linesPerFile, lineWidth int) ([]gitx.ChangedFile, []diffparse.FileDiff) {
	files := make([]gitx.ChangedFile, 0, numFiles)
	diffs := make([]diffparse.FileDiff, 0, numFiles)
	payload := strings.Repeat("x", lineWidth)
	for i := 0; i < numFiles; i++ {
		path := fmt.Sprintf("pkg/mod_%03d/file_%03d.go", i/10, i)
		files = append(files, gitx.ChangedFile{Path: path, Status: gitx.StatusModified})
		lines := make([]diffparse.Line, 0, linesPerFile)
		for j := 0; j < linesPerFile; j++ {
			kind := diffparse.KindAdd
			if j%3 == 0 {
				kind = diffparse.KindDel
			}
			lines = append(lines, diffparse.Line{Kind: kind, Text: payload, NewLine: j + 1})
		}
		diffs = append(diffs, diffparse.FileDiff{
			Path:  path,
			Hunks: []diffparse.Hunk{{Lines: lines}},
		})
	}
	return files, diffs
}

func BenchmarkBuildState1MB(b *testing.B) {
	// 200 files * 100 lines * ~50 bytes ~= 1 MB diff payload.
	files, diffs := makeLargeDiffFixture(200, 100, 50)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		state := BuildState(files, diffs)
		if !state.Truncated {
			b.Fatal("expected truncated state")
		}
	}
}

