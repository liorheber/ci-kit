package cli

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/liorheber/ci-kit/internal/license"
)

func licenseCommand(t *testing.T, dir string, code int, args ...string) string {
	t.Helper()
	var out, stderr bytes.Buffer
	got := Run(append([]string{"--cwd", dir, "license"}, args...), &out, &stderr)
	if got != code {
		t.Fatalf("code %d, want %d, args %v, stdout %s stderr %s", got, code, args, &out, &stderr)
	}
	if code == 2 {
		var envelope struct {
			OK             bool
			Command, Error string
		}
		if out.Len() != 0 || json.Unmarshal(stderr.Bytes(), &envelope) != nil || envelope.OK || envelope.Command != "license" || envelope.Error == "" {
			t.Fatal("bad JSON error", out.String(), stderr.String())
		}
		return envelope.Error
	}
	if stderr.Len() != 0 || HasANSI(out.String()) {
		t.Fatal(out.String(), stderr.String())
	}
	return out.String()
}

func TestLicenseCLI(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("TYPESAFE_API_KEY", "fixture")
	t.Setenv("GITHUB_STEP_SUMMARY", filepath.Join(dir, "summary"))
	t.Setenv("GITHUB_OUTPUT", filepath.Join(dir, "outputs"))
	write(t, dir, "package-lock.json", `{"lockfileVersion":3,"packages":{
 "":{"dependencies":{"pdf":"^1"}},
 "node_modules/pdf":{"version":"1.0.0","license":"MIT","dependencies":{"ink":"2"}},
 "node_modules/ink":{"version":"2.0.0","license":"LicenseRef-Private"},
 "node_modules/other":{"version":"1.0.0","license":"(MIT OR ISC)"}
 }}`)
	write(t, dir, "node_modules/ink/LICENSE", "Restricted terms.\n\n<script>alert()</script>\n")
	write(t, dir, "node_modules/ink/NOTICE", "Author attribution")
	write(t, dir, ".ci-kit.yml", "license:\n  allow: [MIT]\n  deny: [LicenseRef-Private]\n")
	raw := licenseCommand(t, dir, 1, "--json", "--summary", "--report-dir", "reports", "--notices", "draft.md")
	var r license.Report
	if err := json.Unmarshal([]byte(raw), &r); err != nil || r.OK || r.Summary.Allowed != 1 || r.Summary.Blocked != 1 || r.Summary.Review != 1 || r.Decision.SkipReason != "offline" {
		t.Fatal(err, raw)
	}
	if r.Dependencies[0].Via != "pdf" || strings.Contains(raw, "Restricted terms") || r.Notices.Included != 1 || r.Notices.Missing != 2 {
		t.Fatal(raw)
	}
	read := func(path string) string {
		b, err := os.ReadFile(filepath.Join(dir, path))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	if !strings.Contains(read("outputs"), "blocked=1") || !strings.Contains(read("summary"), "ink@2.0.0") || !strings.Contains(read("reports/license.md"), "license.dark.svg") {
		t.Fatal("incomplete exports")
	}
	for _, theme := range []string{"dark", "light"} {
		svg := read("reports/license." + theme + ".svg")
		if !strings.Contains(svg, "ink@2.0.0") || xml.Unmarshal([]byte(svg), new(any)) != nil {
			t.Fatal("invalid SVG report")
		}
	}
	draft := read("draft.md")
	if !strings.Contains(draft, "    <script>") || !strings.Contains(draft, "Author attribution") {
		t.Fatal(draft)
	}
	licenseCommand(t, dir, 2, "--json", "--notices", "draft.md")
	if read("draft.md") != draft {
		t.Fatal("overwrote existing draft")
	}
	md := licenseCommand(t, dir, 1, "--markdown")
	if !strings.Contains(md, "## Dependency licenses") || !strings.Contains(md, "| Dependency | License | Decision |") {
		t.Fatal(md)
	}
	write(t, dir, ".ci-kit.yml", "license:\n  allow: [MIT, LicenseRef-Private, '(MIT OR ISC)']\n")
	licenseCommand(t, dir, 0, "--offline", "--strict")
	licenseCommand(t, dir, 1, "--strict", "--require", "Can redistribute.", "--require", "Can modify.", "--json")
	write(t, dir, ".ci-kit.yml", "license:\n  unknown: fail\n")
	licenseCommand(t, dir, 1, "--json")
}

func TestLicenseEmptyAndInvalid(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("GITHUB_OUTPUT", "")
	raw := licenseCommand(t, dir, 0, "--json")
	var r license.Report
	if err := json.Unmarshal([]byte(raw), &r); err != nil || !r.OK || r.Status != "review" || len(r.Gaps) == 0 {
		t.Fatal(err, raw)
	}
	licenseCommand(t, dir, 1, "--json", "--strict")
	for _, args := range [][]string{
		{"--ai", "--offline"}, {"--provider", "vercel"}, {"--provider", "custom", "--ai"},
		{"--require", " "}, {"--max-requests", "0"}, {"--base", "HEAD", "--notices", "out.md"},
		{"--markdown"}, {"--context", strings.Repeat("a", 2049)}, {"--config", "missing.yml"},
	} {
		licenseCommand(t, dir, 2, append([]string{"--json"}, args...)...)
	}
	for _, policy := range []string{"allow: [MIT], deny: [MIT]", "unknown: pass", "requirements: [true]", "obligations: {attribution: maybe}", "requrements: [yes]"} {
		write(t, dir, ".ci-kit.yml", "license: {"+policy+"}\n")
		licenseCommand(t, dir, 2, "--json")
	}
}
