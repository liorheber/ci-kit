package release

import (
	"strings"
	"testing"

	"github.com/liorheber/ci-kit/internal/diffparse"
)

func TestNumericSettingAndFlagSignals(t *testing.T) {
	for _, tc := range []struct{ old, new, detail string }{
		{`const SESSION_DAYS = 30`, `const SESSION_DAYS = 7`, "SESSION_DAYS changed from 30 to 7"},
		{`export const sessionLifetimeDays: number = 30;`, `export const sessionLifetimeDays: number = 7;`, "sessionLifetimeDays changed from 30 to 7"},
		{`"session_ttl_days": 30,`, `"session_ttl_days": 7,`, "session_ttl_days changed from 30 to 7"},
		{`defaultTimeout := 30 * time.Second`, `defaultTimeout := 45 * time.Second`, "defaultTimeout changed from 30 to 45 (* time.Second)"},
		{`fs.IntVar(&retries, "retries", 4, "retry count")`, `fs.IntVar(&retries, "retries", 2, "retry count")`, "--retries changed from 4 to 2"},
		{`old := flag.String("old", "", "help")`, "", "Removed option --old"},
		{`parser.add_argument('--thing')`, "", "Removed option --thing"},
		{`.option("-b, --before <path>", "help")`, "", "Removed option --before"},
		{`fs.String("before", "", "help")`, `fs.String("before", "", "new help")`, ""},
		{`// parser.add_argument('--ignored')`, "", ""},
		{`fmt.Println("use --old to opt in")`, "", ""},
		{`fmt.Println(" fs.String(\"ignore\", 20, \"help\")")`, "", ""},
		{`console.log("parser.add_argument('--ignored')")`, "", ""},
		{`fs.Float64("alpha", 1.3, "help")`, `fs.Float64("alpha", 2.5, "help")`, ""},
		{`counter := 40`, `counter := 50`, ""},
		{`defaultTimeout := 30 * time.Second`, `defaultTimeout := 7 * time.Hour`, ""},
		{`const SESSION_DAYS = 30`, `const SESSION_HOURS = 7`, ""},
	} {
		t.Run(tc.old, func(t *testing.T) {
			var ch Change
			var s signalSet
			s.scan("api", revision{}, diffparse.Line{Kind: diffparse.KindDel, Text: tc.old})
			s.scan("api", revision{}, diffparse.Line{Kind: diffparse.KindAdd, Text: tc.new})
			s.finish(&ch)
			if ch.Breaking != (tc.detail != "") || tc.detail != "" && ch.Evidence[0].Detail != tc.detail {
				t.Fatalf("%+v", ch)
			}
		})
	}
}

func TestReleaseTrailersAndSignals(t *testing.T) {
	r := revision{sha: strings.Repeat("a", 40), title: "feat(cli)!: update command (#9)", body: "Example\nRelease-Note: none\n\nOther prose\n\nRelease-Note: Use the new interface\nMigration: Replace the old command\nRelease-Group: CLI\nFeature-Flag: beta\nDeprecation: Legacy mode is deprecated"}
	c := parseMessage(r, 0)
	if c.Title != "update command" || c.PR != 9 || c.Kind != "feature" || !c.Breaking || c.Note != "Use the new interface" || c.Source != "trailer" || c.Migration != "Replace the old command" || c.Group != "CLI" || c.Flag != "beta" || c.Deprecated != "Legacy mode is deprecated" {
		t.Fatal(c)
	}
	r.title = "fix: settings"
	r.body = "BREAKING CHANGE: reset\nRelease-Note: none\nSigned-off-by: Person"
	c = parseMessage(r, 0)
	if !c.Breaking || c.Kind != "fix" || c.Note != "none" {
		t.Fatal(c)
	}
	r.body = "Example\nRelease-Note: none\n\nAn explanation."
	c = parseMessage(r, 0)
	if c.Note != "" {
		t.Fatal("middle prose interpreted as policy")
	}
	var s signalSet
	s.scan("api.go", r, diffparse.Line{Kind: diffparse.KindAdd, Text: "// Deprecated: call the replacement"})
	s.finish(&c)
	if c.Deprecated == "" || len(c.Evidence) != 1 {
		t.Fatal(c)
	}
}
