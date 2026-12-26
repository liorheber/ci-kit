package visualdiff

import (
	"encoding/json"
	"image/color"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/liorheber/ci-kit/internal/pngdiff"
	"github.com/liorheber/ci-kit/internal/review"
)

func TestSpatialEvidenceBoundedAndAnonymous(t *testing.T) {
	r := Report{Results: []TargetResult{{Status: "error"}, {Status: "pass"}}}
	for i := 0; i < 10; i++ {
		r.Results = append(r.Results, TargetResult{
			ID: "url:/admin?token=private", Title: "private", Message: "private", BasePNG: "/private/a.png", HeadPNG: "private", DiffPNG: "private", FocusPNG: "private",
			Status: "fail", DiffPixels: 7, Spatial: pngdiff.Spatial{RegionCount: 7, Regions: make([]pngdiff.Region, 5)},
		})
	}
	changes := r.evidence()
	if len(changes) != 8 || changes[0].Target != 3 || len(changes[0].Regions) != 3 || changes[0].RegionCount != 7 {
		t.Fatalf("changes=%+v", changes)
	}
	b, err := json.Marshal(changes)
	if err != nil || strings.Contains(string(b), "private") {
		t.Fatalf("evidence=%s, err=%v", b, err)
	}
}

func TestPairReviewDoesNotChangeThresholds(t *testing.T) {
	for _, name := range []string{"OPENAI_API_KEY", "ANTHROPIC_API_KEY", "TYPESAFE_API_KEY", "JEV_API_KEY", "AI_GATEWAY_API_KEY"} {
		t.Setenv(name, "")
	}
	dir := t.TempDir()
	bg := color.NRGBA{A: 255}
	if err := pngdiff.WriteSolid(filepath.Join(dir, "base.png"), 32, 32, bg); err != nil {
		t.Fatal(err)
	}
	if err := pngdiff.WritePixel(filepath.Join(dir, "head.png"), 32, 32, bg, color.NRGBA{G: 255, A: 255}, 31, 30); err != nil {
		t.Fatal(err)
	}
	opt := Options{Cwd: dir, BasePNG: "base.png", HeadPNG: "head.png", Review: review.Options{AI: true}, MaxDiffPixels: 1}
	got, err := Run(opt)
	if err != nil || !got.OK || got.Analysis != nil || got.Results[0].FocusPNG == "" {
		t.Fatalf("within limits=%+v err=%v", got, err)
	}
	opt.MaxDiffRatio = 0.0001
	got, err = Run(opt)
	if err != nil || got.OK || got.Failures != 1 || got.Analysis == nil || got.Analysis.Skipped == "" {
		t.Fatalf("above limit=%+v err=%v", got, err)
	}
	target := got.Results[0]
	if _, err := os.Stat(target.FocusPNG); err != nil {
		t.Fatal(err)
	}
	if target.Width != 32 || target.Height != 32 || target.RegionCount != 1 || target.Regions[0].Position != "bottom right" {
		t.Fatalf("target=%+v", target)
	}
	for _, text := range []string{Human(got), Markdown(got)} {
		for _, want := range []string{"bottom right", "1×1 at (31, 30)", "pair.focus.png", "Model review", "over limit"} {
			if !strings.Contains(text, want) {
				t.Errorf("missing %q in %s", want, text)
			}
		}
	}
	opt.HeadPNG = target.FocusPNG
	if _, err := Run(opt); err == nil {
		t.Fatal("source artifact would be overwritten")
	}
	opt.HeadPNG = opt.BasePNG
	clean, err := Run(opt)
	if err != nil || !clean.OK || clean.Results[0].FocusPNG != "" {
		t.Fatalf("clean=%+v, err=%v", clean, err)
	}
	if _, err = os.Stat(target.FocusPNG); !os.IsNotExist(err) {
		t.Fatal("stale focus PNG after clean comparison")
	}
}

func TestRejectUnsafeOptions(t *testing.T) {
	for _, o := range []Options{{MaxStories: -1}, {Threshold: math.NaN()}, {MaxDiffPixels: -1}, {MaxDiffRatio: 1.1}, {HeadPNG: "head.png"}, {Review: review.Options{LLM: "openai"}}} {
		o.Cwd = t.TempDir()
		if _, err := Run(o); err == nil || strings.Contains(err.Error(), "resolve head") {
			t.Fatalf("options %+v should fail before git, got %v", o, err)
		}
	}
}

func TestReviewLinkAndOutputSafety(t *testing.T) {
	t.Setenv("GITHUB_RUN_ID", "132")
	t.Setenv("GITHUB_REPOSITORY", "octo/demo")
	t.Setenv("GITHUB_SERVER_URL", "https://github.com")
	r := Report{OmittedTargets: 1, Selected: []StoryTarget{{ID: "x"}}, Results: []TargetResult{{Status: "error", ID: "x\n::notice::spoof\x1b[0m", Message: "private\n# fake"}}, Failures: 1, Errors: 1}
	md := Markdown(r)
	if !strings.Contains(md, "https://github.com/octo/demo/actions/runs/132") || !strings.Contains(md, "--max-stories 2") || strings.Contains(md, "private") {
		t.Fatal(md)
	}
	if h := Human(r); strings.Contains(h, "\n::") || strings.Contains(h, "\n# fake") || strings.Contains(h, "spoof\x1b") {
		t.Fatal(h)
	}
	t.Setenv("GITHUB_REPOSITORY", "octo/demo)[oops](")
	if strings.Contains(Markdown(r), "actions/runs/") {
		t.Fatal("unsafe workflow link")
	}
}

func TestArtifactNamesStableAcrossSanitizedCollisions(t *testing.T) {
	targets := []StoryTarget{{ID: "a/b"}, {ID: "A_b"}, {ID: "a_b-2"}}
	if got := strings.Join(artifactNames(targets), ","); got != "a_b,A_b-2,a_b-2-2" {
		t.Fatal(got)
	}
}

func TestDryRunPNGPairDoesNotSendOrWrite(t *testing.T) {
	dir := t.TempDir()
	got, err := Run(Options{Cwd: dir, BasePNG: "x.png", HeadPNG: "y.png", DryRun: true, Review: review.Options{AI: true}})
	if err != nil || !got.OK || got.Analysis != nil || len(got.Results) != 0 || len(got.Selected) != 1 {
		t.Fatalf("dry-run=%+v, err=%v", got, err)
	}
	if _, err = os.Stat(got.OutputDir); !os.IsNotExist(err) {
		t.Fatal("unexpected dry-run artifacts")
	}
}
