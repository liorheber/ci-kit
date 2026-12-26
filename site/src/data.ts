export const REPO = "https://github.com/liorheber/ci-kit";
export const SITE = "https://ci-kit.com";
export const SUPPORT = "https://buymeacoffee.com/liorheber";

export const INSTALL = {
  curl: `curl -fsSL https://raw.githubusercontent.com/liorheber/ci-kit/main/scripts/install.sh | sh
ci-kit version`,
  action: `- uses: liorheber/ci-kit@v0
  with:
    command: jev-lint
    github-token: \${{ github.token }}`,
  skill: `Install: curl -fsSL https://raw.githubusercontent.com/liorheber/ci-kit/main/scripts/install.sh | sh

Always pass --json. Read ci-kit schema <command> before parsing.

1. ci-kit pr-brief --json --base origin/main
2. ci-kit jev-lint --json --base origin/main
3. ci-kit visual-diff --json --dry-run --base origin/main

Exit codes: 0 pass, 1 findings, 2 error.`,
  go: `go install github.com/liorheber/ci-kit/cmd/ci-kit@latest
ci-kit init
ci-kit jev-lint --base origin/main
ci-kit pr-brief --base origin/main`,
} as const;

export const QUICKSTART = {
  curl: `curl -fsSL https://raw.githubusercontent.com/liorheber/ci-kit/main/scripts/install.sh | sh
ci-kit init
ci-kit jev-lint --base origin/main
ci-kit pr-brief --markdown --base origin/main
ci-kit visual-diff --json --dry-run --base origin/main`,
  actions: `name: PR checks
on:
  pull_request:

permissions:
  contents: read
  pull-requests: write

jobs:
  ci-kit:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4
        with:
          fetch-depth: 0
      - uses: liorheber/ci-kit@v0
        with:
          command: pr-brief
          github-token: \${{ github.token }}
      - uses: liorheber/ci-kit@v0
        with:
          command: jev-lint
          github-token: \${{ github.token }}`,
  skill: `# skills/ci-kit/SKILL.md
name: ci-kit
description: Run ci-kit visual-diff, jev-lint, and pr-brief with --json.

Install: curl -fsSL https://raw.githubusercontent.com/liorheber/ci-kit/main/scripts/install.sh | sh

Always pass --json. Read ci-kit schema <command> before parsing.

1. ci-kit pr-brief --json --base origin/main
2. ci-kit jev-lint --json --base origin/main
3. ci-kit visual-diff --json --dry-run --base origin/main`,
  go: `go install github.com/liorheber/ci-kit/cmd/ci-kit@latest
ci-kit init
ci-kit jev-lint --base origin/main
ci-kit pr-brief --markdown --base origin/main
ci-kit visual-diff --json --dry-run --base origin/main`,
} as const;

export const STORY_CATALOG = [
  "button--primary",
  "button--loading",
  "button--secondary",
  "button--ghost",
  "button--danger",
  "button--icon",
  "input--default",
  "input--error",
  "input--disabled",
  "select--default",
  "checkbox--checked",
  "switch--on",
  "badge--neutral",
  "badge--success",
  "avatar--sm",
  "avatar--lg",
  "card--default",
  "card--interactive",
  "dialog--confirm",
  "dialog--form",
  "drawer--filters",
  "tabs--underline",
  "tabs--pills",
  "toast--success",
  "toast--error",
  "tooltip--top",
  "menu--account",
  "nav--desktop",
  "nav--mobile",
  "table--dense",
  "table--empty",
  "pagination--default",
  "empty--inbox",
  "skeleton--card",
  "spinner--sm",
  "alert--warn",
  "banner--trial",
  "breadcrumb--default",
  "chip--filter",
  "combobox--users",
  "datepicker--range",
  "slider--volume",
  "progress--determinate",
  "accordion--faq",
  "sidebar--collapsed",
  "command--palette",
  "code--block",
  "kbd--shortcut",
  "link--inline",
  "list--activity",
  "stat--kpi",
  "chart--spark",
  "timeline--pr",
  "comment--thread",
  "file--row",
  "upload--dropzone",
  "stepper--checkout",
  "pricing--card",
  "hero--marketing",
  "footer--site",
  "form--login",
  "form--invite",
  "settings--profile",
  "settings--billing",
  "inbox--row",
  "inbox--empty",
  "search--results",
  "search--empty",
  "filter--bar",
  "sort--menu",
  "modal--delete",
  "sheet--share",
  "popover--help",
  "hovercard--user",
  "calendar--month",
  "kanban--column",
  "kanban--card",
  "editor--toolbar",
  "markdown--preview",
  "diff--hunk",
  "commit--row",
  "branch--pill",
  "status--check",
  "review--approve",
  "review--request",
  "label--bug",
  "milestone--bar",
  "project--board",
  "issue--header",
  "pr--header",
  "repo--card",
  "org--switcher",
  "notification--row",
  "theme--toggle",
  "locale--picker",
  "cookie--banner",
  "error--404",
  "error--500",
  "offline--banner",
  "maintenance--page",
  "onboarding--step",
  "invite--accept",
  "billing--invoice",
  "usage--meter",
  "api--key-row",
  "webhook--row",
  "audit--event",
  "role--badge",
  "permission--matrix",
  "session--row",
  "device--row",
  "sso--button",
  "mfa--prompt",
  "password--meter",
  "email--preview",
  "sms--code",
  "map--pin",
  "address--form",
  "phone--input",
  "currency--input",
  "percent--input",
  "tag--input",
  "mention--input",
  "emoji--picker",
  "gif--picker",
  "reaction--bar",
  "presence--dot",
  "typing--indicator",
  "call--controls",
  "video--tile",
  "audio--wave",
  "player--mini",
  "gallery--grid",
  "lightbox--image",
  "cropper--avatar",
  "color--swatch",
  "icon--grid",
  "logo--lockup",
  "wordmark--nav",
  "docs--sidebar",
] as const;

export const SELECTED_STORIES = ["button--primary", "button--loading"] as const;

export type JevQuestion = {
  id: string;
  question: string;
  weight: number;
  probability: number;
  invert: boolean;
};

export type JevScenario = {
  id: string;
  name: string;
  summary: string;
  file: string;
  line: number;
  fail: number;
  warn: number;
  questions: JevQuestion[];
};

export const JEV_SCENARIOS: JevScenario[] = [
  {
    id: "safe-refactor",
    name: "Safe refactor",
    summary: "Rename helpers, keep tests, no schema change.",
    file: "internal/gitx/git.go",
    line: 48,
    fail: 0.75,
    warn: 0.5,
    questions: [
      {
        id: "q0",
        question: "Does this diff alter or drop an existing database column or table?",
        weight: 0.5,
        probability: 0.08,
        invert: false,
      },
      {
        id: "q1",
        question: "Does this change lack a safe default or backfill for existing rows?",
        weight: 0.35,
        probability: 0.06,
        invert: false,
      },
      {
        id: "q2",
        question: "Does this PR include a rollback plan or migration test?",
        weight: 0.15,
        probability: 0.82,
        invert: true,
      },
    ],
  },
  {
    id: "risky-migration",
    name: "Risky migration",
    summary: "Drop a column with no backfill and no rollback test.",
    file: "migrations/014_drop_email.sql",
    line: 3,
    fail: 0.75,
    warn: 0.5,
    questions: [
      {
        id: "q0",
        question: "Does this diff alter or drop an existing database column or table?",
        weight: 0.5,
        probability: 0.94,
        invert: false,
      },
      {
        id: "q1",
        question: "Does this change lack a safe default or backfill for existing rows?",
        weight: 0.35,
        probability: 0.88,
        invert: false,
      },
      {
        id: "q2",
        question: "Does this PR include a rollback plan or migration test?",
        weight: 0.15,
        probability: 0.12,
        invert: true,
      },
    ],
  },
  {
    id: "partial-rollout",
    name: "Partial rollout",
    summary: "Adds a nullable column, tests exist, rollback notes are thin.",
    file: "migrations/015_expires_at.sql",
    line: 2,
    fail: 0.75,
    warn: 0.5,
    questions: [
      {
        id: "q0",
        question: "Does this diff alter or drop an existing database column or table?",
        weight: 0.5,
        probability: 0.71,
        invert: false,
      },
      {
        id: "q1",
        question: "Does this change lack a safe default or backfill for existing rows?",
        weight: 0.35,
        probability: 0.42,
        invert: false,
      },
      {
        id: "q2",
        question: "Does this PR include a rollback plan or migration test?",
        weight: 0.15,
        probability: 0.64,
        invert: true,
      },
    ],
  },
];

export const PR_BRIEF_MARKDOWN = `# PR brief

## Why this happened

Fixes #42

- Classification: bugfix
- Author: unknown
- Branch: \`HEAD\` into \`main\`
- Linked issues: #42
- Commits (1): fix: expire sessions
- Blast radius: 3 file(s) across 3 group(s) (1 added, 2 modified, 0 deleted, 0 renamed); 2 internal importer(s)

## How it's happening

### migrations

- \`added\` \`migrations/001.sql\`

### src/auth

- \`modified\` \`src/auth/session.go\`

### src/ui

- \`modified\` \`src/ui/Button.tsx\`

### Internal callers

- \`src/api/handler.go\`
- \`src/ui/Button.stories.tsx\`

### Key risk areas

- Schema or migration files changed. Confirm rollout order and backward compatibility.
- Auth or security-related paths changed. Review access control and secret handling.
- UI files changed without test files in the same pull request.

### Review checklist

- [ ] Does the title and description match the actual diff?
- [ ] Are linked issues the right ones, and do they describe the user-facing problem?
- [ ] Do visual or interaction changes match the intended states, including empty and error?
- [ ] Are schema changes documented and safe to apply on existing data?
- [ ] Are authz checks still enforced on every changed path?
- [ ] If behavior changed, where is the regression coverage?
- [ ] Have the internal callers of the changed files been considered?`;

export const PR_BRIEF_JSON = `{
  "ok": true,
  "command": "pr-brief",
  "brief": {
    "title": "fix: expire sessions",
    "classification": "bugfix",
    "intent": "Fixes #42",
    "issues": [42],
    "blast_radius": {
      "file_count": 3,
      "added": 1,
      "modified": 2,
      "groups": 3,
      "importer_count": 2,
      "importers": ["src/api/handler.go", "src/ui/Button.stories.tsx"]
    },
    "groups": [
      { "name": "migrations", "files": [{ "path": "migrations/001.sql", "status": "added" }] },
      { "name": "src/auth", "files": [{ "path": "src/auth/session.go", "status": "modified" }] },
      { "name": "src/ui", "files": [{ "path": "src/ui/Button.tsx", "status": "modified" }] }
    ],
    "risks": [
      "Schema or migration files changed. Confirm rollout order and backward compatibility.",
      "Auth or security-related paths changed. Review access control and secret handling.",
      "UI files changed without test files in the same pull request."
    ]
  }
}`;
