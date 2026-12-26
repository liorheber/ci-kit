export const REPO = "https://github.com/liorheber/ci-kit";
export const COFFEE = "https://buymeacoffee.com/liorheber";
// The action version belongs to ci-kit. The PR checkout and base belong to the caller.
export const ACTION_REF = "main";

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
  "cart--empty",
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

export const PR_BRIEF = {
  title: "Refresh checkout",
  classification: "feature",
  intent: "Change the checkout button from blue to green.",
  issues: [],
  author: "alex",
  base_ref: "main",
  head_ref: "refresh-checkout",
  labels: [],
  commits: [{ sha: "a725fe1", subject: "Refresh checkout", body: "", author: "Alex" }],
  blast_radius: {
    file_count: 2,
    added: 0,
    modified: 2,
    deleted: 0,
    renamed: 0,
    groups: 2,
    tags: { code: 1, ui: 1 },
    importer_count: 1,
    importers: ["src/Checkout.tsx"],
  },
  groups: [
    { name: "src", files: [{ path: "src/cart.ts", status: "modified" }] },
    { name: "src/ui", files: [{ path: "src/ui/Button.tsx", status: "modified" }] },
  ],
  risks: ["UI files changed without test files in the same pull request."],
  checklist: [
    "Does the title and description match the actual diff?",
    "Are linked issues the right ones, and do they describe the user-facing problem?",
    "Do visual or interaction changes match the intended states, including empty and error?",
    "If behavior changed, where is the regression coverage?",
    "Have the internal callers of the changed files been considered?",
  ],
};

export const renderBriefMarkdown = (checked: string[]) => `# PR brief

## Why this happened

${PR_BRIEF.intent}

- Classification: ${PR_BRIEF.classification}
- Author: ${PR_BRIEF.author}
- Branch: \`${PR_BRIEF.head_ref}\` into \`${PR_BRIEF.base_ref}\`
- Linked issues: none detected in the title, body, or commits
- Commits (1): ${PR_BRIEF.commits[0].subject}
- Blast radius: 2 file(s) across 2 group(s) (0 added, 2 modified, 0 deleted, 0 renamed); 1 internal importer(s)

## How it's happening

### src

- \`modified\` \`src/cart.ts\`

### src/ui

- \`modified\` \`src/ui/Button.tsx\`

### Internal callers

- \`src/Checkout.tsx\`

### Key risk areas

- ${PR_BRIEF.risks[0]}

### Review checklist

${PR_BRIEF.checklist.map((item) => `- [${checked.includes(item) ? "x" : " "}] ${item}`).join("\n")}
`;
