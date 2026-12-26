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
