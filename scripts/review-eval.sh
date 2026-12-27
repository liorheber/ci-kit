#!/usr/bin/env bash
# Run the reviewer-facing regression cases locally without GitHub or model keys.
set -euo pipefail
cd "$(dirname "$0")/.."
go test -count=1 -run '^Test(ReviewEval|PRProposal|ArtifactCommentFallback|PostReviewRetriesAfterLostResponse|CommentFallbackAndBounds|ReviewGuardrails|ModelFocusUsesPinnedEvidence)' \
  ./internal/githubx ./internal/prbrief ./internal/jevlint ./internal/release ./internal/cidoctor
node --test scripts/visual-*.test.mjs
