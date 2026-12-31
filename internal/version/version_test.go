package version

import "testing"

func TestCurrent(t *testing.T) {
	origVersion, origCommit := Version, Commit
	t.Cleanup(func() {
		Version = origVersion
		Commit = origCommit
	})

	info := Current()
	if info.Name != "ci-kit" {
		t.Fatalf("Name = %q, want %q", info.Name, "ci-kit")
	}
	if info.Version != origVersion || info.Commit != origCommit {
		t.Fatalf("Current() = %+v, want version=%q commit=%q", info, origVersion, origCommit)
	}

	Version = "1.2.3"
	Commit = "abc1234"
	updated := Current()
	if updated != (Info{Name: "ci-kit", Version: "1.2.3", Commit: "abc1234"}) {
		t.Fatalf("updated Current() = %+v", updated)
	}
}
