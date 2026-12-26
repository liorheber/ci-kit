package imports

import "testing"

func TestExtractTSImports(t *testing.T) {
	src := "import { Button } from './Button'\nconst x = require('./x')\n"
	refs := Extract("src/ui/Button.stories.tsx", src)
	if len(refs) < 2 {
		t.Fatalf("refs=%#v", refs)
	}
	if Resolve("src/ui/Button.stories.tsx", "./Button") != "src/ui/Button" {
		t.Fatalf("resolve=%s", Resolve("src/ui/Button.stories.tsx", "./Button"))
	}
}
