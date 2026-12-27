package initcmd

import _ "embed"

const prFile = ".github/workflows/ci-kit.yml"

// The same files can be pasted into .github/workflows without installing
// ci-kit locally. In that case lint falls back to a temporary policy.
//
//go:embed templates/ci-kit.yml
var offlineWorkflow string

//go:embed templates/ci-kit-ai.yml
var aiWorkflow string

func prWorkflow(ai bool) string {
	if ai {
		return aiWorkflow
	}
	return offlineWorkflow
}
