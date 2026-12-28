package prbrief

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestCommentPairsHTTPChangeWithSpecificTest(t *testing.T) {
	opt := fixture(t, map[string]string{"readme": "ok"}, map[string]string{
		"api/submit.go": `package api
import web "net/http"
func sendOrder() {
//line other.go:900
  do(web.MethodPost, endpoint+"/orders")
}`,
		"api/cases_test.go": `package api
func TestOther(t *testing.T) { fake.sendOrder() }
func TestSubmitOnce(t *testing.T) { sendOrder() }`,
		"other/fake_test.go": "package api\nfunc TestWrong(t *testing.T){ sendOrder() }",
	})
	write(t, opt.Cwd, "api/submit.go", "package api")
	got, err := Run(opt)
	if err != nil {
		t.Fatal(err)
	}
	md := CommentMarkdown(got.Brief, nil)
	visible, more, _ := strings.Cut(md, "<details>")
	for _, want := range []string{"duplicate orders?", got.Head + "/api/submit.go#L5", "Related test", got.Head + "/api/cases_test.go#L3"} {
		if !strings.Contains(visible, want) {
			t.Errorf("missing %s in %s", want, visible)
		}
	}
	if !strings.Contains(more, "go test ./api -run '^TestSubmitOnce$'") || strings.Contains(visible, "TestSubmitOnce") {
		t.Fatal(md)
	}
	raw, err := json.Marshal(modelEvidence(got.Brief))
	if err != nil || !strings.Contains(string(raw), `"http_method_argument":"POST"`) || !strings.Contains(string(raw), `"changed_test_file_calls_function":true`) {
		t.Fatal(err, string(raw))
	}
	for _, bad := range []string{"orders", "TestSubmitOnce", "cases_test", "sendOrder", "other.go", "endpoint", "private"} {
		if strings.Contains(string(raw), bad) {
			t.Fatalf("%q in model input %s", bad, raw)
		}
	}
}
func TestCommentSkipsUnverifiedMethodAndTestNames(t *testing.T) {
	opt := fixture(t, map[string]string{"a": "x"}, map[string]string{
		"api/store.go": `package api
import "net/http"
func store(){ invoke(http.MethodPost,"/orders?key=private") }`,
		"api/other.go": `package api
import "other/http"
func other(){ invoke(http.MethodPost, "/examples") }`,
		"api/store_test.go": `package api
func TestOther(t *testing.T){ receiver.store() }`,
	})
	got, err := Run(opt)
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range got.Brief.ReviewPlan {
		if item.question != "" || item.example != nil || (item.Path == "api/other.go" && item.method != "") {
			t.Fatalf("%+v", item)
		}
	}
	if md := CommentMarkdown(got.Brief, nil); strings.Contains(md, "private") || strings.Contains(md, "TestOther") || strings.Contains(md, "examples") {
		t.Fatal(md)
	}
}

func TestPRBriefSeparatesImportsFromFunctionCalls(t *testing.T) {
	b := Brief{ReviewPlan: []ReviewItem{
		{Path: "pkg/util.go", Callers: []Reference{{Kind: "package", Status: "unchanged"}, {Kind: "package", Status: "modified"}}},
		{Path: "widget.ts", Callers: []Reference{{Kind: "import", Status: "modified"}}},
	}}
	raw, err := json.Marshal(modelEvidence(b))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"package_importers":2`, `"package_importer_changed":true`, `"module_importers":1`, `"module_importer_changed":true`} {
		if !strings.Contains(string(raw), want) {
			t.Errorf("missing %s in %s", want, raw)
		}
	}
	if strings.Contains(string(raw), "caller") {
		t.Fatal(string(raw))
	}
}
