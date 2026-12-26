package diffparse

import "testing"

func TestParseUnifiedAddedLines(t *testing.T) {
	diff := `diff --git a/src/ui/Button.tsx b/src/ui/Button.tsx
--- a/src/ui/Button.tsx
+++ b/src/ui/Button.tsx
@@ -1,3 +1,4 @@
 import React from "react";
+import moment from "moment";
 export function Button() {
   return null;
 }
`
	files := ParseUnified(diff)
	if len(files) != 1 {
		t.Fatalf("files=%d", len(files))
	}
	if files[0].Path != "src/ui/Button.tsx" {
		t.Fatalf("path=%s", files[0].Path)
	}
	added := AddedLines(files[0])
	if len(added) != 1 || added[0].Text != `import moment from "moment";` || added[0].NewLine != 2 {
		t.Fatalf("added=%#v", added)
	}
}

func TestParseUnifiedHunkBodyDashesAndPluses(t *testing.T) {
	diff := `diff --git a/db/query.sql b/db/query.sql
--- a/db/query.sql
+++ b/db/query.sql
@@ -1,4 +1,4 @@
 SELECT 1;
--- old sql comment
+-- new sql comment
+++ marker line
 SELECT 2;
`
	files := ParseUnified(diff)
	if len(files) != 1 {
		t.Fatalf("files=%d, want 1", len(files))
	}
	if files[0].Path != "db/query.sql" || files[0].OldPath != "db/query.sql" {
		t.Fatalf("paths corrupted: path=%q old_path=%q", files[0].Path, files[0].OldPath)
	}
	if len(files[0].Hunks) != 1 {
		t.Fatalf("hunks=%d, want 1", len(files[0].Hunks))
	}
	lines := files[0].Hunks[0].Lines
	if len(lines) != 5 {
		t.Fatalf("lines=%d (%#v), want 5", len(lines), lines)
	}
	if lines[1].Kind != KindDel || lines[1].Text != "-- old sql comment" || lines[1].OldLine != 2 {
		t.Fatalf("line[1]=%#v", lines[1])
	}
	if lines[2].Kind != KindAdd || lines[2].Text != "-- new sql comment" || lines[2].NewLine != 2 {
		t.Fatalf("line[2]=%#v", lines[2])
	}
	if lines[3].Kind != KindAdd || lines[3].Text != "++ marker line" || lines[3].NewLine != 3 {
		t.Fatalf("line[3]=%#v", lines[3])
	}
	if lines[4].Kind != KindContext || lines[4].Text != "SELECT 2;" || lines[4].OldLine != 3 || lines[4].NewLine != 4 {
		t.Fatalf("line[4]=%#v", lines[4])
	}
}

func TestParseUnifiedMarkdownSeparatorDeleteAndAdd(t *testing.T) {
	diff := `diff --git a/docs/guide.md b/docs/guide.md
--- a/docs/guide.md
+++ b/docs/guide.md
@@ -1,3 +1,3 @@
 # Title
--- 
+++ 
 Body
`
	files := ParseUnified(diff)
	if len(files) != 1 {
		t.Fatalf("files=%d, want 1", len(files))
	}
	if files[0].Path != "docs/guide.md" || files[0].OldPath != "docs/guide.md" {
		t.Fatalf("paths corrupted: path=%q old_path=%q", files[0].Path, files[0].OldPath)
	}
	added := AddedLines(files[0])
	if len(added) != 1 || added[0].Text != "++ " || added[0].NewLine != 2 {
		t.Fatalf("added=%#v", added)
	}
}

func TestParseUnifiedTopLevelBDirectory(t *testing.T) {
	diff := `diff --git a/b/main.go b/b/main.go
--- a/b/main.go
+++ b/b/main.go
@@ -1,2 +1,3 @@
 package b
+// added
 func F() {}
diff --git a/b/deleted.go b/b/deleted.go
--- a/b/deleted.go
+++ /dev/null
@@ -1,1 +0,0 @@
-package b
diff --git a/b/old.go b/b/new.go
--- a/b/old.go
+++ b/b/new.go
@@ -1,1 +1,1 @@
-package old
+package new
`
	files := ParseUnified(diff)
	if len(files) != 3 {
		t.Fatalf("files=%d, want 3", len(files))
	}
	if files[0].Path != "b/main.go" || files[0].OldPath != "b/main.go" {
		t.Fatalf("files[0]=%#v", files[0])
	}
	if files[1].Path != "b/deleted.go" || files[1].OldPath != "b/deleted.go" {
		t.Fatalf("files[1]=%#v", files[1])
	}
	if files[2].Path != "b/new.go" || files[2].OldPath != "b/old.go" {
		t.Fatalf("files[2]=%#v", files[2])
	}
}

func TestParseUnifiedNoPhantomTrailingContextLine(t *testing.T) {
	diff := "diff --git a/a.go b/a.go\n" +
		"--- a/a.go\n" +
		"+++ b/a.go\n" +
		"@@ -1,2 +1,3 @@\n" +
		" package a\n" +
		"+var x = 1\n" +
		" var y = 2\n"

	files := ParseUnified(diff)
	if len(files) != 1 || len(files[0].Hunks) != 1 {
		t.Fatalf("files=%#v", files)
	}
	lines := files[0].Hunks[0].Lines
	if len(lines) != 3 {
		t.Fatalf("got %d lines (%#v), want 3 (no phantom trailing context line)", len(lines), lines)
	}
	if lines[2].Kind != KindContext || lines[2].Text != "var y = 2" || lines[2].OldLine != 2 || lines[2].NewLine != 3 {
		t.Fatalf("last line=%#v", lines[2])
	}
}

func TestParseUnifiedEmptyDiff(t *testing.T) {
	if files := ParseUnified(""); len(files) != 0 {
		t.Fatalf("expected 0 files for empty diff, got %#v", files)
	}
}

