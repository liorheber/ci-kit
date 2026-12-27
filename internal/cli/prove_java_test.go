package cli

import (
	"fmt"
	"os/exec"
	"reflect"
	"strings"
	"testing"

	"github.com/liorheber/ci-kit/internal/exitcode"
)

func TestProveJavaBoundaryReplay(t *testing.T) {
	const body = "package shop; public class Limit { public static boolean allow(int x) { return x >= 73; } }"
	dir := proveRepo(t, "src/main/java/shop/Limit.java", body, strings.Replace(body, ">=", ">", 1))
	preview := proveResult(t, dir, exitcode.OK, "--base", "HEAD^", "--dry-run")
	if len(preview.Files) != 1 || len(preview.Edits) != 1 {
		t.Fatal(preview)
	}
	version, err := exec.Command("javac", "-version").Output()
	var major int
	if n, _ := fmt.Sscanf(string(version), "javac %d", &major); err != nil || n != 1 || major < 17 {
		t.Skip("needs JDK 17+")
	}
	report := proveResult(t, dir, exitcode.Findings, "--base", "HEAD^", "--trust")
	if len(report.Changes) != 1 || report.Status != "changed" || report.Exercised != 1 {
		t.Fatal(report)
	}
	c := report.Changes[0]
	if c.Function != "Limit.allow" || !reflect.DeepEqual(c.Input.Args, []any{float64(73)}) || c.Before.Value != true || c.After.Value != false {
		t.Fatal(c)
	}
	replay := proveResult(t, dir, exitcode.Findings, strings.Fields(c.Replay)[2:]...)
	if replay.Compared != 1 || replay.Sources["replay"] != 1 || len(replay.Changes) != 1 || !reflect.DeepEqual(c.Input.Args, replay.Changes[0].Input.Args) || c.Before.Value != replay.Changes[0].Before.Value || c.After.Value != replay.Changes[0].After.Value {
		t.Fatal(replay)
	}
}
