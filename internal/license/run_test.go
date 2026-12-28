package license

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWorkflowFromPolicyToEvidence(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("TYPESAFE_API_KEY", "fixture")
	const evidence = "Personal use only. Credit the author."
	writeManifest(t, dir, ".ci-kit.yml", `license:
  context: We sell software.
  requirements:
    - Allow commercial use.
  obligations:
    attribution: warn
`)
	writeManifest(t, dir, "package-lock.json", `{"lockfileVersion":3,"packages":{"node_modules/font":{"version":"2.0.0"}}}`)
	writeManifest(t, dir, "node_modules/font/LICENSE", evidence)
	writeManifest(t, dir, "node_modules/font/NOTICE", "Copyright holder")
	calls := 0
	o := Options{Cwd: dir, MaxRequests: 1, Transport: mockProvider(func(req *http.Request) (*http.Response, error) {
		calls++
		data, _ := io.ReadAll(req.Body)
		if !strings.Contains(string(data), evidence) || !strings.Contains(string(data), "Allow commercial use.") || !strings.Contains(string(data), "We sell software.") {
			t.Fatal("absent policy input")
		}
		return reply(200, `{"answers":{
 "check_0":{"choice":"violated","confidence":0.91},
 "check_1":{"choice":"required","confidence":0.97},
 "source_0":{"choice":"1","confidence":0.99}
 }}`), nil
	})}
	preview, err := Run(o)
	if err != nil || calls != 0 || preview.Decision.Planned != 1 || preview.Status != "review" || !preview.PolicyConfigured {
		t.Fatal(preview, err)
	}
	o.AI = true
	o.Notices = "draft.md"
	r, err := Run(o)
	if err != nil || calls != 1 || r.OK || r.Summary.Blocked != 1 || r.Summary.Warnings != 1 || r.Notices.Included != 1 {
		t.Fatal(r, err)
	}
	if !strings.Contains(r.View().Overview(), "font@2.0.0") || !strings.Contains(r.Render(true), "Personal use only") || !strings.Contains(r.Render(false), "Unmet requirement") {
		t.Fatal(r)
	}
	b, err := os.ReadFile(filepath.Join(dir, o.Notices))
	if err != nil || !strings.Contains(string(b), evidence) || !strings.Contains(string(b), "Copyright holder") {
		t.Fatal("missing notices")
	}
}

func TestNoticesExcludeUnusableFiles(t *testing.T) {
	dir := t.TempDir()
	writeManifest(t, dir, "package-lock.json", inventoryLock)
	writeManifest(t, dir, "node_modules/a/LICENSE", "password=must-not-appear")
	o := Options{Cwd: dir, Require: []string{"Allow commercial use."}, Notices: "draft.md", MaxRequests: 1}
	r, err := Run(o)
	if err != nil || r.Notices.Missing != 1 || r.Decision.Planned != 0 || r.Status != "review" {
		t.Fatal(r, err)
	}
	raw, _ := json.Marshal(r)
	draft, err := os.ReadFile(filepath.Join(dir, o.Notices))
	if err != nil || strings.Contains(string(raw)+string(draft), "must-not-appear") {
		t.Fatal("sensitive text exposed")
	}
}

func TestPassageAlignment(t *testing.T) {
	for _, text := range []string{"First\n\nSecond\nThird", "Single line", strings.Repeat("one\r\ntwo\n", 150)} {
		state := makeState(text, "")
		var restored string
		for _, p := range state.Passages {
			if p.Line != strings.Count(restored, "\n")+1 {
				t.Fatal("incorrect line reference")
			}
			restored += p.Text
		}
		if text != restored || len(state.Passages) > 8 {
			t.Fatal("unexpected passage boundaries")
		}
	}
}
