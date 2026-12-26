# pr-brief

Posts a sticky pull request comment with two sections:

1. **Why this happened**: intent, linked issues, classification, commits, blast radius
2. **How it's happening**: files grouped by module, internal callers, risk areas, review checklist

The command is fully deterministic. It reads git history and the pull request payload. No API key is required.

## Usage

```yaml
name: PR brief
on:
  pull_request:
    types: [opened, synchronize, reopened, edited]

permissions:
  contents: read
  pull-requests: write

jobs:
  brief:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4
        with:
          fetch-depth: 0
      - uses: liorheber/ci-kit/actions/pr-brief@v0.2.0
        with:
          github-token: ${{ github.token }}
```
