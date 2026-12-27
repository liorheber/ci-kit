package visualdiff

import (
	"image"
	"sync"
	"testing"
)

func TestPreviewChoosesLargestFailureDeterministically(t *testing.T) {
	results := []TargetResult{
		{ID: "pass", Status: "pass", DiffPixels: 20},
		{ID: "z", Status: "fail", DiffPixels: 10},
		{ID: "a", Status: "fail", DiffPixels: 10},
		{ID: "x", Status: "fail", DiffPixels: 5},
	}
	var wg sync.WaitGroup
	var p preview
	for i, r := range results {
		wg.Add(1)
		go func() { defer wg.Done(); p.consider(r, [3]image.Image{image.NewGray(image.Rect(0, 0, i+1, 1))}) }()
	}
	wg.Wait()
	v := (Report{Results: results, Failures: 3}).view(&p)
	if len(v.Rows) != 1 || v.Rows[0][0].Label != "Target 3" || v.Focus[0] == nil || v.Focus[0].Bounds().Dx() != 3 {
		t.Fatal(v)
	}
}
