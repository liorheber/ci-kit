package release

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"
)

const (
	remoteHead    = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	remoteBase    = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	remoteProject = "team/demo"
	releaseLink   = "https://github.com/team/demo/releases/tag/untagged-test"
)

type remoteStub func(req *http.Request) (*http.Response, error)

func (f remoteStub) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

type requestStep struct {
	route    string
	status   int
	response any
	check    func(map[string]any)
}

func response(route string, status int, body any) requestStep {
	return requestStep{route: route, status: status, response: body}
}

func checkWrite(route string, body any, check func(map[string]any)) requestStep {
	return requestStep{route: route, status: 200, response: body, check: check}
}

// Each test specifies the exact requests it expects. A single unexpected
// call, including following a redirect or touching the wrong ref, fails.
func fakeRemote(t *testing.T, steps ...requestStep) *remote {
	t.Helper()
	t.Cleanup(func() {
		if len(steps) > 0 {
			t.Errorf("missed request: %s", steps[0].route)
		}
	})
	rr, err := newRemote(Options{Repo: remoteProject, Token: "secret-token", Transport: remoteStub(func(req *http.Request) (*http.Response, error) {
		route := req.Method + " " + strings.TrimPrefix(req.URL.RequestURI(), "/repos/"+remoteProject)
		if req.URL.Scheme != "https" || req.URL.Host != "api.github.com" || req.Header.Get("Authorization") != "Bearer secret-token" {
			t.Fatalf("invalid GitHub request for %s", route)
		}
		if len(steps) == 0 {
			t.Fatalf("unexpected request: %s", route)
		}
		step := steps[0]
		steps = steps[1:]
		if step.route != route {
			t.Fatalf("got %s, want %s", route, step.route)
		}
		if step.check != nil {
			var m map[string]any
			if err := json.NewDecoder(req.Body).Decode(&m); err != nil {
				t.Fatal(err)
			}
			step.check(m)
		}
		body, err := json.Marshal(step.response)
		if err != nil {
			t.Fatal(err)
		}
		h := http.Header{}
		if step.status == 302 {
			h.Set("Location", "https://example.com/private")
		}
		return &http.Response{StatusCode: step.status, Header: h, Body: io.NopCloser(strings.NewReader(string(body)))}, nil
	})})
	if err != nil {
		t.Fatal(err)
	}
	return rr
}

func TestRemoteBoundaries(t *testing.T) {
	for _, name := range []string{"GITHUB_TOKEN", "GH_TOKEN", "INPUT_GITHUB_TOKEN"} {
		t.Setenv(name, "")
	}
	for _, o := range []Options{
		{Repo: "owner/.."}, {Repo: "owner//repo"}, {Repo: "owner/test?foo"}, {Repo: "foo/%2e"}, {Repo: "owner/Δ"},
		{Repo: remoteProject, Labels: true}, {Repo: remoteProject, Remember: true}, {Repo: remoteProject, History: true}, {Repo: remoteProject, Draft: true},
	} {
		if _, err := newRemote(o); err == nil {
			t.Errorf("accepted %#v", o)
		}
	}
	if _, err := newRemote(Options{Repo: remoteProject, PR: 1}); err != nil {
		t.Fatal(err)
	}
	for _, step := range []requestStep{
		response("GET /pulls/1", 302, "secret-token"),
		response("GET /pulls/1", 403, "secret-token"),
		response("GET /pulls/1", 200, strings.Repeat("secret-token", 500000)),
		response("GET /pulls/1", 200, map[string]any{"number": 1}),
	} {
		if _, err := fakeRemote(t, step).pull(1); err == nil || strings.Contains(err.Error(), "secret-token") {
			t.Fatal("invalid or sensitive response accepted")
		}
	}
}

func TestRemoteLabelScope(t *testing.T) {
	before := response("GET /pulls/12", 200, map[string]any{
		"number": 12, "title": "new widget", "body": "notes", "base": map[string]string{"sha": remoteBase}, "head": map[string]string{"sha": remoteHead},
		"labels": []map[string]string{{"name": "team"}, {"name": "release:local"}, {"name": "release:docs"}, {"name": "release:feature"}},
	})
	r := fakeRemote(t, before,
		response("GET /labels/release:user-facing", 404, nil),
		checkWrite("POST /labels", nil, func(m map[string]any) {
			if m["name"] != "release:user-facing" {
				t.Fatal(m)
			}
		}),
		before,
		checkWrite("POST /issues/12/labels", nil, func(m map[string]any) {
			if !reflect.DeepEqual(m["labels"], []any{"release:user-facing"}) {
				t.Fatal(m)
			}
		}),
		response("DELETE /issues/12/labels/release:docs", 200, nil))
	if err := r.labels(12, remoteHead, []string{"release:user-facing", "release:feature", "release:user-facing"}); err != nil {
		t.Fatal(err)
	}
	if err := fakeRemote(t).labels(12, remoteHead, []string{"release:local"}); err == nil {
		t.Fatal("unknown label accepted")
	}
	if err := fakeRemote(t, before).labels(12, remoteBase, nil); err == nil {
		t.Fatal("stale PR accepted")
	}
	if err := fakeRemote(t, before).labels(12, remoteHead, []string{"release:docs", "release:feature"}); err != nil {
		t.Fatal(err)
	}
}

func draftFixture(head, body string) remoteRelease {
	return remoteRelease{ID: 1, Tag: "v1.2.3", Name: "v1.2.3", Draft: true, Target: head, Body: markedBody("v1.2.3", head, body), URL: releaseLink}
}

const listDrafts = "GET /releases?per_page=25&page=1"
const tagPath = "GET /git/ref/tags/v1.2.3"

func TestRemoteDraftCreateRepeatAndAdvance(t *testing.T) {
	created := draftFixture(remoteHead, "One\nTwo")
	missing := response(tagPath, 404, nil)
	r := fakeRemote(t, response(listDrafts, 200, []remoteRelease{}), missing,
		response("GET /git/commits/"+remoteHead, 200, map[string]string{"sha": remoteHead}),
		checkWrite("POST /releases", created, func(m map[string]any) {
			if m["draft"] != true || m["body"] != created.Body || m["target_commitish"] != remoteHead || m["tag_name"] != created.Tag {
				t.Fatal(m)
			}
		}))
	if link, err := r.draft(created.Tag, remoteHead, "One\r\nTwo"); err != nil || link != releaseLink {
		t.Fatal(link, err)
	}
	r = fakeRemote(t, response(listDrafts, 200, []remoteRelease{created}), missing, response("GET /releases/1", 200, created))
	if _, err := r.draft(created.Tag, remoteHead, "One\nTwo"); err != nil {
		t.Fatal(err)
	}

	old := draftFixture(remoteBase, "First")
	r = fakeRemote(t, response(listDrafts, 200, make([]remoteRelease, 25)), response("GET /releases?per_page=25&page=2", 200, []remoteRelease{old}),
		response(tagPath, 200, map[string]any{"object": map[string]string{"type": "tag", "sha": remoteBase}}),
		response("GET /git/tags/"+remoteBase, 200, map[string]any{"object": map[string]string{"type": "commit", "sha": remoteHead}}),
		response("GET /compare/"+remoteBase+"..."+remoteHead+"?per_page=1", 200, map[string]string{"status": "ahead"}),
		response("GET /releases/1", 200, old),
		checkWrite("PATCH /releases/1", created, func(m map[string]any) {
			if len(m) != 2 || m["target_commitish"] != remoteHead || m["body"] != created.Body {
				t.Fatal("must not change publication state", m)
			}
		}))
	if _, err := r.draft(old.Tag, remoteHead, "One\nTwo"); err != nil {
		t.Fatal(err)
	}
}

func TestRemoteDraftRejectsUnsafeOperations(t *testing.T) {
	old := draftFixture(remoteHead, "First")
	published := old
	published.Draft = false
	edited := old
	edited.Body = "Edited " + edited.Body
	stale := draftFixture(remoteBase, "Previous")
	missing := response(tagPath, 404, nil)
	list := response(listDrafts, 200, []remoteRelease{old})
	for _, steps := range [][]requestStep{
		{response(listDrafts, 200, []remoteRelease{}), missing, response("GET /git/commits/"+remoteHead, 404, nil)},
		{response(listDrafts, 200, []remoteRelease{published})},
		{response(listDrafts, 200, []remoteRelease{old, old})},
		{response(listDrafts, 200, []remoteRelease{edited}), missing},
		{list, missing, response("GET /releases/1", 200, published)},
		{list, response(tagPath, 200, map[string]any{"object": map[string]string{"type": "commit", "sha": remoteBase}})},
		{response(listDrafts, 200, []remoteRelease{stale}), missing, response("GET /compare/"+remoteBase+"..."+remoteHead+"?per_page=1", 200, map[string]string{"status": "behind"})},
	} {
		if _, err := fakeRemote(t, steps...).draft(old.Tag, remoteHead, "replacement"); err == nil {
			t.Fatal("unsafe draft update")
		}
	}
	if _, err := fakeRemote(t).draft("../tag", remoteHead, "n"); err == nil {
		t.Fatal("invalid tag")
	}
}

func TestRemoteMemoryIsolatedAndOptimistic(t *testing.T) {
	data := []byte(`{"version":1}`)
	refRoute := "GET /git/ref/heads/ci-kit-releases"
	createTree := checkWrite("POST /git/trees", map[string]string{"sha": remoteBase}, func(m map[string]any) {
		if _, exists := m["base_tree"]; exists {
			t.Fatal("memory must be isolated")
		}
		if m["tree"].([]any)[0].(map[string]any)["path"] != "releases.json" {
			t.Fatal(m)
		}
	})
	createCommit := checkWrite("POST /git/commits", map[string]string{"sha": remoteHead}, func(m map[string]any) {
		if len(m["parents"].([]any)) != 0 || m["tree"] != remoteBase {
			t.Fatal(m)
		}
	})
	r := fakeRemote(t, response(refRoute, 404, nil), createTree, createCommit, checkWrite("POST /git/refs", nil, func(m map[string]any) {
		if m["ref"] != "refs/heads/ci-kit-releases" || m["sha"] != remoteHead {
			t.Fatal(m)
		}
	}))
	if b, sha, err := r.readMemory(); b != nil || sha != "" || err != nil {
		t.Fatal(b, sha, err)
	}
	if err := r.writeMemory(data, ""); err != nil {
		t.Fatal(err)
	}
	ref := response(refRoute, 200, map[string]any{"object": map[string]string{"type": "commit", "sha": remoteHead}})
	file := "GET /contents/releases.json?ref=" + remoteHead
	r = fakeRemote(t, ref, response(file, 200, map[string]string{"type": "file", "encoding": "base64", "content": base64.StdEncoding.EncodeToString(data)}),
		response("GET /git/commits/"+remoteHead, 200, map[string]any{"tree": map[string]string{"sha": remoteBase}}),
		checkWrite("POST /git/trees", map[string]string{"sha": remoteBase}, func(m map[string]any) {
			if m["base_tree"] != remoteBase {
				t.Fatal(m)
			}
		}),
		checkWrite("POST /git/commits", map[string]string{"sha": remoteBase}, func(m map[string]any) {
			if !reflect.DeepEqual(m["parents"], []any{remoteHead}) {
				t.Fatal(m)
			}
		}),
		requestStep{route: "PATCH /git/refs/heads/ci-kit-releases", status: 422, check: func(m map[string]any) {
			if m["force"] != false {
				t.Fatal(m)
			}
		}})
	if b, sha, err := r.readMemory(); string(b) != string(data) || sha != remoteHead || err != nil {
		t.Fatal(b, sha, err)
	}
	if err := r.writeMemory(data, remoteHead); !errors.Is(err, errMemoryConflict) {
		t.Fatalf("expected conflict, got %v", err)
	}
	if _, _, err := fakeRemote(t, ref, response(file, 404, nil)).readMemory(); err == nil {
		t.Fatal("unrecognized branch")
	}
	if err := fakeRemote(t).writeMemory([]byte("bad json"), ""); err == nil {
		t.Fatal("invalid input")
	}
}
