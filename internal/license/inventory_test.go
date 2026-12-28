package license

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func writeManifest(t *testing.T, root, file, body string) {
	t.Helper()
	dest := filepath.Join(root, file)
	if err := os.MkdirAll(filepath.Dir(dest), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dest, []byte(body), 0644); err != nil {
		t.Fatal(err)
	}
}

func discovery(t *testing.T, root, base string) Inventory {
	t.Helper()
	inv, err := Discover(root, base)
	if err != nil {
		t.Fatal(err)
	}
	return inv
}

func inventoryMIT(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile("../../LICENSE")
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestInventoryGoVendorAndModuleCache(t *testing.T) {
	root, cache := t.TempDir(), t.TempDir()
	t.Setenv("GOMODCACHE", cache)
	writeManifest(t, root, "api/go.mod", `module test.local/api
go 1.22
require (
	example.com/widget v1.0.0
	example.com/User v1.2.0 // indirect
	example.com/unavailable v0.0.1
	example.com/fork v1.0.0
)
replace example.com/fork => ../fork
`)
	writeManifest(t, root, "api/go.sum", "history.invalid/test v2.0.0 h1:stale")
	writeManifest(t, root, "api/vendor/example.com/widget/LICENSE", inventoryMIT(t))
	writeManifest(t, root, "api/vendor/example.com/widget/NOTICE.txt", "author")
	writeManifest(t, cache, "example.com/widget@v1.0.0/LICENSE", "wrong")
	writeManifest(t, cache, "example.com/!user@v1.2.0/LICENSE.md", "custom terms")
	writeManifest(t, cache, "example.com/fork@v1.0.0/LICENSE", "wrong")
	writeManifest(t, root, "api/vendor/example.com/widget/go.mod", "invalid")
	inv := discovery(t, root, "")
	if inv.Total != 4 || len(inv.Manifests) != 1 || len(inv.Gaps) != 0 {
		t.Fatalf("inventory: %+v", inv)
	}
	d := inv.Dependencies
	if d[0].License != "MIT" || d[0].Notice != "author" || !d[0].Direct || d[0].Issue != "" {
		t.Errorf("vendor: %+v", d[0])
	}
	if d[1].Direct || d[1].Text != "custom terms" || d[1].License != "" || d[1].Source != "$GOMODCACHE/example.com/!user@v1.2.0/LICENSE.md" {
		t.Errorf("cache: %+v", d[1])
	}
	if d[2].Issue == "" || d[3].Issue == "" || d[3].Text != "" {
		t.Errorf("unexpected approvals: %+v", d[2:])
	}
}

func TestInventoryNPMHoistingAndLockEvidence(t *testing.T) {
	root := t.TempDir()
	writeManifest(t, root, "web/package-lock.json", `{
		"lockfileVersion":3,
		"packages":{
			"": {"dependencies":{"parent":"1.0.0"}},
			"node_modules/parent":{"version":"1.0.0","dependencies":{"@org/a":"^2","b":"2"},"license":"MIT"},
			"node_modules/@org/a":{"version":"2.1.0","license":"Apache-2.0","resolved":"https://registry.invalid/not-in-json"},
			"node_modules/parent/node_modules/b":{"version":"2.0.0","license":"SEE LICENSE IN LICENSE"}
		}
	}`)
	writeManifest(t, root, "web/node_modules/parent/package.json", `{"name":"parent","version":"1.0.0","license":"MIT"}`)
	writeManifest(t, root, "web/node_modules/parent/LICENSE", inventoryMIT(t))
	writeManifest(t, root, "web/node_modules/parent/node_modules/b/COPYING", "test terms")
	inv := discovery(t, root, "")
	if inv.Total != 3 || len(inv.Gaps) != 0 {
		t.Fatalf("inventory: %+v", inv)
	}
	a, parent, b := inv.Dependencies[0], inv.Dependencies[1], inv.Dependencies[2]
	if a.Direct || a.Via != "parent" || a.License != "Apache-2.0" || a.Source != "web/package-lock.json" || a.Issue != "" {
		t.Errorf("hoisted: %+v", a)
	}
	if !parent.Direct || parent.Unverified || parent.Source != "web/node_modules/parent/LICENSE" || parent.Issue != "" {
		t.Errorf("parent: %+v", parent)
	}
	if b.Direct || b.Via != "parent" || b.License != "" || b.Text != "test terms" || b.Issue != "" {
		t.Errorf("nested: %+v", b)
	}
	payload, err := json.Marshal(inv)
	if err != nil || strings.Contains(string(payload), "not-in-json") || strings.Contains(string(payload), "test terms") {
		t.Fatal("raw registry or license text exported")
	}
}

func TestInventoryNoLockFollowsInstalledGraph(t *testing.T) {
	root := t.TempDir()
	writeManifest(t, root, "package.json", `{"devDependencies":{"a":"^1","missing":"file:../other"}}`)
	writeManifest(t, root, "node_modules/a/package.json", `{"name":"a","version":"1.1.0","dependencies":{"b":"^1"}}`)
	writeManifest(t, root, "node_modules/b/package.json", `{"name":"b","version":"1.0.0","dependencies":{"a":"^1"},"license":"MIT"}`)
	writeManifest(t, root, "node_modules/extra/package.json", "malformed")
	inv := discovery(t, root, "")
	if inv.Total != 3 || len(inv.Gaps) != 1 || inv.Dependencies[0].Issue == "" || inv.Dependencies[1].Issue == "" || inv.Dependencies[2].Via != "a" || inv.Dependencies[2].License != "MIT" {
		t.Fatalf("fallback: %+v", inv)
	}
}

func TestInventoryConflictsAndUnsafeEvidence(t *testing.T) {
	for _, tc := range []struct{ name, file, body string }{
		{"version", "package.json", `{"version":"2.0.0","license":"MIT"}`},
		{"metadata", "package.json", `{"version":"1.0.0","license":"ISC"}`},
		{"binary", "LICENSE", "one\x00two"},
		{"oversize", "LICENSE", strings.Repeat("a", maxEvidence+1)},
		{"extra", "LICENSE-APACHE", "additional conditions"},
		{"ambiguous", "LICENCE-Custom", "other terms"},
		{"type", "LICENSE", "\x1b[31m"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			writeManifest(t, root, "package-lock.json", inventoryLock)
			writeManifest(t, root, "node_modules/a/LICENSE", inventoryMIT(t))
			writeManifest(t, root, "node_modules/a/"+tc.file, tc.body)
			if d := discovery(t, root, "").Dependencies[0]; d.Issue == "" {
				t.Fatal("expected manual review")
			}
		})
	}
}

const inventoryLock = `{"lockfileVersion":2,"packages":{"node_modules/a":{"version":"1.0.0","license":"MIT"}}}`

func TestInventoryPreapprovalRequiresUnmodifiedTerms(t *testing.T) {
	root := t.TempDir()
	writeManifest(t, root, "package-lock.json", inventoryLock)
	mit := inventoryMIT(t)
	for _, text := range []string{mit + "\nNo commercial use.", strings.Replace(mit, "Copyright (c)", "Copyright (c) non-commercial only", 1), "MIT License\nAll rights reserved."} {
		writeManifest(t, root, "node_modules/a/LICENSE", text)
		d := discovery(t, root, "").Dependencies[0]
		if !d.Unverified || d.Issue != "" || d.Text != text {
			t.Fatal("modified license must remain eligible for text checks but never match the preapproved form")
		}
	}
	writeManifest(t, root, "node_modules/a/LICENSE", mit)
	writeManifest(t, root, "package-lock.json", strings.Replace(inventoryLock, "MIT", "ISC", 1))
	if d := discovery(t, root, "").Dependencies[0]; d.Issue == "" {
		t.Fatal("missed identifier conflict")
	}
}

func TestInventoryNeverFollowsSymlinksOrLockTraversal(t *testing.T) {
	root, outside := t.TempDir(), t.TempDir()
	writeManifest(t, root, "package-lock.json", `{"lockfileVersion":3,"packages":{
		"node_modules/a":{"version":"1.0.0","license":"MIT"},
		"node_modules/../../outside":{"version":"1.0.0"},
		"node_modules/b":{"version":"1.0.0"}
	}}`)
	writeManifest(t, outside, "LICENSE", "outside")
	writeManifest(t, root, "node_modules/b/package.json", `{"version":"1.0.0"}`)
	if err := os.Symlink(outside, filepath.Join(root, "node_modules/a")); err != nil {
		t.Skip(err)
	}
	if err := os.Symlink(filepath.Join(outside, "LICENSE"), filepath.Join(root, "node_modules/b/LICENSE")); err != nil {
		t.Fatal(err)
	}
	inv := discovery(t, root, "")
	if inv.Total != 2 || len(inv.Gaps) == 0 {
		t.Fatalf("inventory: %+v", inv)
	}
	for _, d := range inv.Dependencies {
		if d.Text != "" || d.Issue == "" {
			t.Fatal("linked license approved")
		}
	}
}

func TestInventoryReportsGapsAndInvalidManifests(t *testing.T) {
	root := t.TempDir()
	if len(discovery(t, root, "").Gaps) == 0 {
		t.Fatal("empty tree approved")
	}
	writeManifest(t, root, "package-lock.json", `{"lockfileVersion":1}`)
	if len(discovery(t, root, "").Gaps) == 0 {
		t.Fatal("unsupported lock approved")
	}
	writeManifest(t, root, "package.json", `{"dependencies":{"missing":"*"}}`)
	writeManifest(t, root, "package-lock.json", `{"lockfileVersion":3,"packages":{"":{},"node_modules/a":{"version":"1.0.0","dependencies":{"absent":"*"}}}}`)
	if len(discovery(t, root, "").Gaps) < 2 {
		t.Fatal("missed unresolved graph")
	}
	for _, file := range []string{"go.mod", "package.json", "package-lock.json"} {
		dir := t.TempDir()
		writeManifest(t, dir, file, "invalid-private-field")
		if _, err := Discover(dir, ""); err == nil || strings.Contains(err.Error(), "invalid-private-field") {
			t.Fatalf("invalid %s: %v", file, err)
		}
	}
}

func TestInventoryCompareWorkingTreeToGit(t *testing.T) {
	root := t.TempDir()
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-c", "core.hooksPath=/dev/null", "-c", "user.email=test@example.invalid", "-c", "user.name=test", "-c", "commit.gpgSign=false"}, args...)...)
		cmd.Dir = root
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("fixture git: %v %s", err, out)
		}
	}
	git("init", "-q")
	writeManifest(t, root, ".gitignore", "ignored/\n")
	writeManifest(t, root, "app/ignored/package.json", "invalid")
	writeManifest(t, root, "app/package-lock.json", inventoryLock)
	writeManifest(t, root, "app/go.mod", "module app\nrequire example.com/a v1.0.0\n")
	writeManifest(t, root, "app/vendor/example.com/a/LICENSE", "terms")
	git("add", ".")
	git("commit", "-qm", "base")
	dir := filepath.Join(root, "app")
	writeManifest(t, dir, "package-lock.json", strings.Replace(inventoryLock, `"version":"1.0.0","license":"MIT"`, `"license": "MIT", "version":"1.0.0"`, 1))
	if inv := discovery(t, dir, "HEAD"); inv.Total != 2 || len(inv.Dependencies) != 0 || inv.Base == "" {
		t.Fatalf("unchanged: %+v", inv)
	}
	writeManifest(t, dir, "vendor/example.com/a/LICENSE", "revised terms")
	if inv := discovery(t, dir, "HEAD"); len(inv.Dependencies) != 1 || inv.Dependencies[0].Change.Kind != "evidence" || inv.Dependencies[0].Text != "revised terms" {
		t.Fatalf("vendor change: %+v", inv)
	}
	writeManifest(t, dir, "package-lock.json", strings.Replace(inventoryLock, "MIT", "ISC", 1))
	if inv := discovery(t, dir, "HEAD"); len(inv.Dependencies) != 2 || inv.Dependencies[1].Change.PreviousLicense != "MIT" || inv.Dependencies[1].Change.Kind != "metadata" {
		t.Fatalf("identifier change: %+v", inv)
	}
	if _, err := Discover(dir, "--invalid"); err == nil {
		t.Fatal("invalid ref accepted")
	}
}
