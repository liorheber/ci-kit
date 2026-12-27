package cli

import (
	"encoding/json"
	"fmt"
	"os/exec"
	"reflect"
	"strings"
	"testing"

	"github.com/liorheber/ci-kit/internal/exitcode"
)

func TestProvePythonDependencyFixtures(t *testing.T) {
	if err := exec.Command("python3", "-I", "-c", "import sqlite3").Run(); err != nil {
		t.Skip("python3 with sqlite3 unavailable")
	}
	const src = `import datetime, sqlite3, sys

def no_network(event, args):
    if event.startswith("socket."): raise AssertionError("network access")
sys.addaudithook(no_network)

def checkout(db, client, *, clock):
    assert isinstance(db, sqlite3.Connection)
    assert db.execute("pragma database_list").fetchone()[2] == ""
    assert db.execute("SELECT * FROM items").fetchall() == [(7, "x'); DROP TABLE items; --")]
    assert clock().isoformat() == "1970-01-01T01:00:00+01:00"
    assert clock.now(datetime.timezone.utc).hour == 0
    assert clock.today().day == 1 and clock.time() == 0
    result = client.get("https://shop.invalid/items")
    assert result.status_code == 200
    result.json()["value"] = -1
    assert result.json()["value"] == 7
    db.row_factory = sqlite3.Row
    db.execute("UPDATE items SET id = id + 1")
    assert client.post("https://shop.invalid/new", json={"id": 7}).status_code == 201
    return "same"
`
	dir := proveRepo(t, "shop.py", src, strings.Replace(src, "id + 1", "id + 2", 1))
	const call = `{"path":"shop.py","function":"checkout","typed":true,"args":[{"$sqlite":{"tables":{"items":{"columns":["id","text"],"rows":[[7,"x'); DROP TABLE items; --"]]}}}},{"$http":[{"method":"GET","url":"https://shop.invalid/items","status":200,"json":{"value":7}},{"method":"POST","url":"https://shop.invalid/new","request_json":{"id":7},"status":201,"json":null}]}],"kwargs":{"clock":{"$clock":"1970-01-01T01:00:00+01:00"}}}`
	write(t, dir, "calls", call)
	r := proveResult(t, dir, exitcode.Findings, "--trust", "--base", "HEAD^", "--chosen", "calls", "--recorded-only")
	if len(r.Changes) != 1 || len(r.Skipped) != 0 {
		t.Fatal(r)
	}
	c := r.Changes[0]
	if c.Before.Value != "same" || c.After.Value != "same" {
		t.Fatal(c)
	}
	for i, after := range []any{c.Before.After, c.After.After} {
		got, err := json.Marshal(after.(map[string]any)["fixtures"])
		want := fmt.Sprintf(`[{"$sqlite":{"items":[[%d,"x'); DROP TABLE items; --"]]}},{"$http":[0,1]},{"$clock":["now","now","today","time"]}]`, i+8)
		if err != nil || string(got) != want {
			t.Fatalf("fixture state %s, want %s", got, want)
		}
	}
	again := proveResult(t, dir, exitcode.Findings, strings.Fields(c.Replay)[2:]...)
	if len(again.Changes) != 1 || !reflect.DeepEqual(again.Changes[0].Before, c.Before) || !reflect.DeepEqual(again.Changes[0].After, c.After) {
		t.Fatal(again)
	}
}

func TestProvePythonInvalidDependencyFixtures(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 unavailable")
	}
	const src = `import sys
def no_network(event, args):
    if event.startswith("socket."): raise AssertionError("network access")
sys.addaudithook(no_network)
def check(obj):
    if hasattr(obj, "now"):
        try:
            for _ in range(65): obj.now()
        except Exception: pass
    if hasattr(obj, "request"):
        try: obj.post("https://example.invalid", json={"private": "do-not-emit"})
        except Exception: pass
    return 1
`
	dir := proveRepo(t, "m.py", src, strings.Replace(src, "return 1", "return 2", 1))
	const route = `{"method":"POST","url":"https://example.invalid","status":200,"json":{}}`
	invalid := []string{
		`{"$clock":"2024-01-02T00:00:00"}`, `{"$clock":"invalid"}`,
		`{"$clock":"2024-01-02T00:00:00Z"}`, // too many calls, even if caught
		`{"$sqlite":{"sql":"SELECT 1"}}`,
		`{"$sqlite":{"tables":{"bad;DROP":{"columns":["id"],"rows":[]}}}}`,
		`{"$sqlite":{"tables":{"items":{"columns":["id"],"rows":[[1,2]]}}}}`,
		`{"$sqlite":{"tables":{"items":{"columns":["id"],"rows":[` + strings.Repeat("[1],", 128) + `[1]]}}}}`,
		`{"$http":[` + route + `]}`, // unexpected body, even though the target catches the error
		`{"$http":[` + route + `,` + route + `]}`,
		`{"$http":[{"method":"GET","url":"file:///tmp","status":200,"json":{}}]}`,
	}
	var calls strings.Builder
	for _, desc := range invalid {
		fmt.Fprintf(&calls, `{"path":"m.py","function":"check","typed":true,"args":[%s]}`+"\n", desc)
	}
	write(t, dir, "calls", calls.String())
	r := proveResult(t, dir, exitcode.Error, "--trust", "--base", "HEAD^", "--chosen", "calls", "--recorded-only")
	raw, _ := json.Marshal(r)
	if r.Compared != 0 || len(r.Skipped) != 1 || r.Skipped[0].Reason != "invalid_fixture" ||
		r.Skipped[0].Count != len(invalid) || strings.Contains(string(raw), "do-not-emit") {
		t.Fatal(r)
	}
}

func TestProvePythonDependencyScope(t *testing.T) {
	if err := exec.Command("python3", "-I", "-c", "import sqlite3").Run(); err != nil {
		t.Skip("python3 with sqlite3 unavailable")
	}
	const src = `import sqlite3
last = None
def check(db, n):
    global last
    if isinstance(db, dict): return n if db == {"$sqlite": False} else object()
    if n == 3: return object()
    if last is not None:
        try: last.execute("SELECT 1")
        except sqlite3.ProgrammingError: pass
        else: return object()
    last = db
    if db.execute("SELECT * FROM items").fetchall(): return object()
    db.execute("INSERT INTO items VALUES (?)", (n,))
    return n
`
	dir := proveRepo(t, "m.py", src, src+"# revision\n")
	const call = `{"path":"m.py","function":"check","typed":true,"args":[{"$sqlite":{"tables":{"items":{"columns":["id"],"rows":[]}}}},%d]}`
	write(t, dir, "calls", fmt.Sprintf(call+"\n"+call+"\n", 1, 2)+`{"path":"m.py","function":"check","args":[{"$sqlite":false},3]}`)
	r := proveResult(t, dir, exitcode.OK, "--trust", "--base", "HEAD^", "--chosen", "calls", "--recorded-only")
	if r.Compared != 3 || len(r.Skipped) != 0 {
		t.Fatal(r)
	}
}

func TestProveFixtureSequenceAndSnapshot(t *testing.T) {
	if err := exec.Command("python3", "-I", "-c", "import sqlite3").Run(); err != nil {
		t.Skip("python3 with sqlite3 unavailable")
	}
	const src = `saved = None
def lookup(db):
    global saved
    if db is not None:
        saved = db
        return None
    return saved.execute("select sum(id) from items").fetchone()[0] + 1
def unchanged(db):
    db.execute("PRAGMA reverse_unordered_selects=OFF")
    return 0
`
	dir := proveRepo(t, "m.py", src, strings.NewReplacer("+ 1", "+ 2", "=OFF", "=ON").Replace(src))
	const db = `{"$sqlite":{"tables":{"items":{"columns":["id"],"rows":[[1],[2]]}}}}`
	write(t, dir, "calls", `{"path":"m.py","function":"lookup","typed":true,"args":[null],"prior_args":[[`+db+`]]}
{"path":"m.py","function":"unchanged","typed":true,"args":[`+db+`]}
`)
	r := proveResult(t, dir, 1, "--base", "HEAD^", "--trust", "--inputs", "calls", "--recorded-only")
	if r.Compared != 2 || len(r.Changes) != 1 || r.Changes[0].Before.Value != float64(4) || r.Changes[0].After.Value != float64(5) {
		t.Fatal(r)
	}
	proveResult(t, dir, 1, strings.Fields(r.Changes[0].Replay)[2:]...)
}

func TestProveFixtureConstructorAndResponseOrder(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 unavailable")
	}
	const src = `class Client:
    def __init__(self, http, catch):
        try:
            http.get("https://example.invalid")
        except Exception:
            if catch: raise ValueError()
            raise
    def load(self): return 1
def keys(http):
    return list(http.get("https://example.invalid").json())
`
	dir := proveRepo(t, "m.py", src, strings.Replace(strings.Replace(src, "example.invalid", "other.invalid", 1), "return list", "return sorted", 1))
	const client = `{"$http":[{"method":"GET","url":"https://example.invalid","status":200,"json":{"z":1,"a":2}}]}`
	write(t, dir, "calls", `{"path":"m.py","function":"Client().load","typed":true,"args":[{"args":[`+client+`,true]}]}
{"path":"m.py","function":"Client().load","typed":true,"args":[{"args":[`+client+`,false]}]}
{"path":"m.py","function":"keys","typed":true,"args":[`+client+`]}
`)
	r := proveResult(t, dir, 1, "--base", "HEAD^", "--trust", "--inputs", "calls", "--recorded-only")
	if r.Compared != 1 || len(r.Changes) != 1 || r.Changes[0].Function != "keys" || len(r.Skipped) != 1 || r.Skipped[0].Reason != "invalid_fixture" || r.Skipped[0].Count != 2 {
		t.Fatal(r)
	}
	proveResult(t, dir, 1, strings.Fields(r.Changes[0].Replay)[2:]...)
}
