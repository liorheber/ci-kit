package cli

import (
	"fmt"
	"os/exec"
	"reflect"
	"strings"
	"testing"
)

func TestProveFeedback(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 unavailable")
	}
	const base = `def apply(code: str, key: str):
    if code[::-1] == "xyz":
        return 0 if key[::-1] == "abc" else 0
    return 0
`
	dir := proveRepo(t, "app.py", base, strings.Replace(base, "return 0 if", "return 1 if", 1))
	write(t, dir, "calls.jsonl", `{"path":"app.py","function":"apply","args":["zyx","other"]}
{"path":"app.py","function":"apply","args":["more","cba"]}
`)
	args := []string{"--base", "HEAD^", "--inputs", "calls.jsonl", "--trust"}
	plain := proveResult(t, dir, 0, args...)
	if plain.Exploration != nil || plain.Compared == 0 {
		t.Fatal(plain)
	}
	r := proveResult(t, dir, 1, append(args, "--explore")...)
	if r.Exploration == nil || r.Exploration.Changes != 1 || r.Exploration.Attempts > 24 || r.Exploration.Compared == 0 || len(r.Changes) != 1 {
		t.Fatal(r)
	}
	x := r.Changes[0]
	replay := proveResult(t, dir, 1, strings.Fields(x.Replay)[2:]...)
	if replay.Changes[0].Replay != x.Replay {
		t.Fatal(replay)
	}
}

func TestProveMinimize(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 unavailable")
	}
	const base = "def score(text: str):\n    return 0\n"
	dir := proveRepo(t, "app.py", base, strings.Replace(base, "return 0", "return 1 if text.endswith('!') else 2", 1))
	write(t, dir, "calls.jsonl", `{"path":"app.py","function":"score","args":["long message!"]}`)
	r := proveResult(t, dir, 1, "--base", "HEAD^", "--inputs", "calls.jsonl", "--trust", "--minimize", "--max-inputs", "1")
	if len(r.Changes) != 1 || r.Compared != 1 || len(r.Reductions) != 1 || r.Changes[0].Input.Args[0] != "long message!" {
		t.Fatal(r)
	}
	short := r.Reductions[0]
	if short.ChangeIndex != 0 || short.Input.Args[0] != "!" {
		t.Fatal(short)
	}
	replay := proveResult(t, dir, 1, strings.Fields(short.Replay)[2:]...)
	if replay.Changes[0].After.Value != float64(1) || replay.Changes[0].Replay != short.Replay {
		t.Fatal(replay)
	}
}

func TestProveExploreWithoutInitialLineHits(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 unavailable")
	}
	const base = `def fee(*, ref: str, passcode: str):
    if ref[::-1] == "red" and passcode[::-1] == "blue":
        return 45
    return 15
`
	dir := proveRepo(t, "app.py", base, strings.Replace(base, "return 45", "return 70", 1))
	write(t, dir, "calls.jsonl", `{"path":"app.py","function":"fee","args":[],"kwargs":{"ref":"der","passcode":"x"}}
{"path":"app.py","function":"fee","args":[],"kwargs":{"ref":"other","passcode":"eulb"}}
`)
	args := []string{"--base", "HEAD^", "--inputs", "calls.jsonl", "--trust"}
	plain := proveResult(t, dir, 0, args...)
	if len(plain.LineCoverage) != 1 || len(plain.LineCoverage[0].Base)+len(plain.LineCoverage[0].Head) != 0 {
		t.Fatal(plain)
	}
	result := proveResult(t, dir, 1, append(args, "--explore")...)
	if len(result.Changes) != 1 || result.Exploration.Changes != 1 || result.Exploration.Attempts > 24 {
		t.Fatal(result)
	}
	c := result.Changes[0]
	if c.Input.Kwargs["ref"] != "der" || c.Input.Kwargs["passcode"] != "eulb" {
		t.Fatal(c)
	}
	replayed := proveResult(t, dir, 1, strings.Fields(c.Replay)[2:]...)
	if len(replayed.Changes) != 1 || replayed.Changes[0].Replay != c.Replay {
		t.Fatal(replayed)
	}
}

func TestProveRaggedRows(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip(err)
	}
	const base = `def join(rows):
    result = []
    for row in rows:
        if len(row) != 2:
            continue
        result.append(str(row[0]) + str(row[1]))
    return result
`
	dir := proveRepo(t, "rows.py", base, strings.Replace(base, "!= 2", "> 2", 1))
	r := proveResult(t, dir, 1, "--base", "HEAD^", "--trust")
	for _, c := range r.Changes {
		if c.After.Kind == "throw" && c.After.Value == "IndexError" && c.Before.Kind == "return" && c.Input.Source == "generated" {
			return
		}
	}
	t.Fatal(r)
}

func TestProveExploreCombinations(t *testing.T) {
	const js = `export function cost(a, b) {return a[3] === "J" && b[4] === "W" ? 17 : 3}`
	for _, tc := range []struct{ path, target, runtime, src string }{
		{"fee.mjs", "cost", "node", js},
		{"fee.ts", "cost", "node", strings.Replace(js, "a, b", "a: string, b: string", 1)},
		{"fee.go", "Cost", "go", `package fee
func Cost(a,b string) int { if len(a)>3 && a[3]=='J' && len(b)>4 && b[4]=='W' {return 17}; return 3 }`},
		{"src/main/java/Fee.java", "Fee.cost", "javac", `public class Fee {
  public static int cost(String a,String b) {
    return a.length()>3 && a.charAt(3)=='J' && b.length()>4 && b.charAt(4)=='W' ? 17 : 3;
  }
}`},
	} {
		t.Run(tc.path, func(t *testing.T) {
			if _, err := exec.LookPath(tc.runtime); err != nil {
				t.Skip(err)
			}
			if tc.runtime == "javac" {
				version, _ := exec.Command("javac", "-version").Output()
				var n int
				if _, err := fmt.Sscanf(string(version), "javac %d", &n); err != nil || n < 17 {
					t.Skip("requires JDK 17")
				}
			}
			if tc.path == "fee.ts" && exec.Command("node", "-e", "if(!process.features.typescript) process.exit(1)").Run() != nil {
				t.Skip("requires TypeScript")
			}
			dir := proveRepo(t, tc.path, tc.src, strings.Replace(tc.src, "17", "19", 1))
			seed := `{"path":"` + tc.path + `","function":"` + tc.target + `","args":`
			write(t, dir, "calls.jsonl", seed+`["runJ","x"]}`+"\n"+seed+`["z","unitW"]}`)
			result := proveResult(t, dir, 1, "--base", "HEAD^", "--trust", "--inputs", "calls.jsonl", "--explore")
			if result.Exploration == nil || result.Exploration.Changes != 1 || result.Exploration.Attempts > 24 || len(result.Changes) != 1 {
				t.Fatal(result)
			}
			c := result.Changes[0]
			if c.Before.Value != float64(17) || c.After.Value != float64(19) {
				t.Fatal(c)
			}
			again := proveResult(t, dir, 1, strings.Fields(c.Replay)[2:]...)
			if len(again.Changes) != 1 || again.Changes[0].Replay != c.Replay || again.Exploration != nil {
				t.Fatal(again)
			}
		})
	}
}

func TestProveExploreVerifiesIndirectExport(t *testing.T) {
	if exec.Command("node", "-e", "require('node:inspector')").Run() != nil {
		t.Skip("Node inspector unavailable")
	}
	const src = `function quote(factor, n) {
  return Number(n) * factor
}
export const price = quote.bind(null, 2)
`
	dir := proveRepo(t, "fees.mjs", src, strings.Replace(src, "Number(n) * factor", "factor * Number(n)", 1))
	args := []string{"--base", "HEAD^", "--trust"}
	for _, mode := range [][]string{args, append(args, "--explore")} {
		got := proveResult(t, dir, 0, mode...)
		if got.Status != "unchanged" || len(got.LineCoverage) != 1 || got.LineCoverage[0].VerifiedCaller == nil ||
			got.LineCoverage[0].VerifiedCaller.Function != "price" || !reflect.DeepEqual(got.LineCoverage[0].Base, []int{2}) || !reflect.DeepEqual(got.LineCoverage[0].Head, []int{2}) {
			t.Fatal(got)
		}
	}

	const hidden = `function quote(factor, n) {
  if (factor === 0) {
    return n + 1
  }
  return n
}
export const price = quote.bind(null, 2)
`
	dir = proveRepo(t, "fees.mjs", hidden, strings.Replace(hidden, "n + 1", "n + 2", 1))
	for _, mode := range [][]string{args, append(args, "--explore")} {
		missed := proveResult(t, dir, 2, mode...)
		if missed.Status != "partial" || len(missed.LineCoverage) != 1 || missed.LineCoverage[0].VerifiedCaller != nil {
			t.Fatal(missed)
		}
	}
}

func TestProveIncompleteChannel(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip(err)
	}
	const src = `package events
func Stream(n int) <-chan int {
 if n==0 {return nil}
 events:=make(chan int,1)
 events<-n
 close(events)
 return events
}
`
	dir := proveRepo(t, "events.go", src, strings.Replace(src, "events<-n", "events<-(n+0)", 1))
	got := proveResult(t, dir, 2, "--trust", "--base", "HEAD^")
	if got.Status != "partial" || got.Compared == 0 {
		t.Fatal(got)
	}
	for _, skip := range got.Skipped {
		if skip.Reason == "go_stream_pending_generated" {
			return
		}
	}
	t.Fatal(got.Skipped)
}
