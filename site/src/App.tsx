import { useState } from "react";
import { INSTALL, QUICKSTART, REPO } from "./data";
import { CodeBlock } from "./components/CodeBlock";
import { CopyButton } from "./components/CopyButton";
import { JevLintDemo } from "./components/JevLintDemo";
import { PrBriefDemo } from "./components/PrBriefDemo";
import { VisualDiffDemo } from "./components/VisualDiffDemo";

const INSTALL_TABS = [
  { id: "go", label: "go install", code: INSTALL.go, title: "Go" },
  { id: "curl", label: "curl | sh", code: INSTALL.curl, title: "Release binary" },
  { id: "action", label: "GitHub Action", code: INSTALL.action, title: "actions/jev-lint" },
  { id: "skill", label: "Agent SKILL.md", code: INSTALL.skill, title: "skills/ci-kit/SKILL.md" },
] as const;

const START_TABS = [
  { id: "actions", label: "GitHub Actions", code: QUICKSTART.actions, title: ".github/workflows/pr-checks.yml" },
  { id: "cli", label: "Local CLI", code: QUICKSTART.cli, title: "terminal" },
  { id: "skill", label: "Agent SKILL.md", code: QUICKSTART.skill, title: "skills/ci-kit/SKILL.md" },
] as const;

export default function App() {
  const [install, setInstall] = useState<(typeof INSTALL_TABS)[number]["id"]>("go");
  const [start, setStart] = useState<(typeof START_TABS)[number]["id"]>("actions");
  const installTab = INSTALL_TABS.find((t) => t.id === install) ?? INSTALL_TABS[0];
  const startTab = START_TABS.find((t) => t.id === start) ?? START_TABS[0];

  return (
    <div className="min-h-screen overflow-x-hidden">
      <header className="sticky top-0 z-20 border-b border-line bg-ink/90 backdrop-blur">
        <div className="mx-auto flex max-w-6xl items-center justify-between gap-4 px-5 py-3">
          <a href="#top" className="flex items-center gap-2 font-semibold tracking-tight">
            <svg width="24" height="24" viewBox="0 0 24 24" fill="none" aria-hidden="true">
              <rect x="1" y="1" width="22" height="22" rx="6" stroke="#d7f25a" />
              <path d="M7 12.2 10.2 15.4 17 8.6" stroke="#d7f25a" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" />
            </svg>
            ci-kit
          </a>
          <nav className="hidden items-center gap-5 text-sm text-mute md:flex">
            <a href="#visual-diff" className="hover:text-paper">
              visual-diff
            </a>
            <a href="#jev-lint" className="hover:text-paper">
              jev-lint
            </a>
            <a href="#pr-brief" className="hover:text-paper">
              pr-brief
            </a>
            <a href="#start" className="hover:text-paper">
              quick start
            </a>
          </nav>
          <a
            href={REPO}
            className="rounded-md bg-paper px-3 py-1.5 text-sm font-medium text-ink"
          >
            GitHub
          </a>
        </div>
      </header>

      <main id="top">
        <section className="mx-auto grid max-w-6xl grid-cols-1 items-start gap-8 px-4 py-12 sm:px-5 lg:grid-cols-[minmax(0,1.05fr)_minmax(0,0.95fr)] lg:gap-10 lg:py-20">
          <div className="min-w-0">
            <h1 className="max-w-[16ch] text-4xl font-semibold tracking-tight md:text-6xl md:leading-[1.05]">
              Stateless CI tools that run in 19 ms
            </h1>
            <p className="mt-5 max-w-[58ch] text-base leading-7 text-mute md:text-lg">
              Locally for coding agents and natively in GitHub Actions. One Go binary. Three
              commands. No dashboard, no database, no second source of truth.
            </p>
            <div className="mt-8 flex flex-wrap gap-3">
              <a
                href="#start"
                className="rounded-md bg-lime px-4 py-2 text-sm font-medium text-ink"
              >
                Install ci-kit
              </a>
              <a href={REPO} className="hairline rounded-md px-4 py-2 text-sm text-paper">
                liorheber/ci-kit
              </a>
            </div>
          </div>

          <div className="panel min-w-0 rounded-2xl p-4">
            <div className="mb-3 flex flex-wrap gap-1.5">
              {INSTALL_TABS.map((tab) => (
                <button
                  key={tab.id}
                  type="button"
                  onClick={() => setInstall(tab.id)}
                  className={`rounded-md px-2.5 py-1.5 text-xs ${
                    install === tab.id ? "tab-active" : "hairline text-mute"
                  }`}
                >
                  {tab.label}
                </button>
              ))}
            </div>
            <div className="mb-2 flex items-center justify-between">
              <span className="mono text-[11px] text-mute">{installTab.title}</span>
              <CopyButton value={installTab.code} />
            </div>
            <pre className="mono overflow-x-auto rounded-xl bg-ink p-4 text-[12.5px] leading-6">
              {installTab.code}
            </pre>
          </div>
        </section>

        <section className="border-y border-line">
          <div className="mx-auto grid max-w-6xl grid-cols-2 md:grid-cols-4">
            {[
              ["19 ms", "jev-lint deterministic fixture"],
              ["0", "external databases or dashboards"],
              ["66", "Go race-tested specs"],
              ["1", "Go binary, linux and darwin"],
            ].map(([value, label]) => (
              <div key={label} className="min-w-0 border-line px-4 py-6 sm:px-5 md:border-l md:first:border-l-0">
                <div className="text-3xl font-semibold tracking-tight">{value}</div>
                <div className="mt-1 text-sm text-mute">{label}</div>
              </div>
            ))}
          </div>
        </section>

        <VisualDiffDemo />
        <JevLintDemo />
        <PrBriefDemo />

        <section id="buy-build" className="border-t border-line py-20">
          <div className="mx-auto max-w-6xl px-4 sm:px-5">
            <h2 className="max-w-[18ch] text-3xl font-semibold tracking-tight md:text-4xl">
              Buy the stateful products. Build the pull request checks.
            </h2>
            <p className="mt-4 max-w-[65ch] text-[15px] leading-7 text-mute">
              If a check is already a function of the diff, the files, this run of screenshots,
              or package metadata on base and head, it belongs next to the code.
            </p>
            <div className="mt-10 grid grid-cols-1 gap-4 md:grid-cols-2">
              <div className="rounded-2xl border border-line-strong bg-panel p-5">
                <h3 className="text-lg font-medium">Still buy</h3>
                <ul className="mt-4 space-y-3 text-sm leading-6 text-mute">
                  <li>Production error tracking with durable history</li>
                  <li>Long-lived visual review across releases</li>
                  <li>Identity, billing, and multi-region queues</li>
                  <li>Anything that must store and serve data over time</li>
                </ul>
              </div>
              <div className="rounded-2xl border border-lime/40 bg-panel p-5">
                <h3 className="text-lg font-medium">Build with ci-kit</h3>
                <ul className="mt-4 space-y-3 text-sm leading-6 text-mute">
                  <li>Changed-code visual diffs scoped through the import graph</li>
                  <li>Deterministic lint on changed lines, optional Jev questions</li>
                  <li>Why-then-How pull request briefs with blast radius</li>
                  <li>Sticky comments for humans, --json for agents</li>
                </ul>
              </div>
            </div>
          </div>
        </section>

        <section id="start" className="border-t border-line py-20">
          <div className="mx-auto max-w-6xl px-4 sm:px-5">
            <h2 className="text-3xl font-semibold tracking-tight md:text-4xl">Quick start</h2>
            <p className="mt-4 max-w-[65ch] text-[15px] leading-7 text-mute">
              Checkout with fetch-depth 0. Grant pull-requests: write for the sticky comment.
              Agents should pass --json and read ci-kit schema first.
            </p>
            <div className="mt-8 flex flex-wrap gap-2">
              {START_TABS.map((tab) => (
                <button
                  key={tab.id}
                  type="button"
                  onClick={() => setStart(tab.id)}
                  className={`rounded-md px-3 py-1.5 text-sm ${
                    start === tab.id ? "tab-active" : "hairline text-mute"
                  }`}
                >
                  {tab.label}
                </button>
              ))}
            </div>
            <div className="mt-4">
              <CodeBlock code={startTab.code} title={startTab.title} />
            </div>
          </div>
        </section>
      </main>

      <footer className="border-t border-line py-8">
        <div className="mx-auto flex max-w-6xl flex-col gap-2 px-4 text-sm text-mute sm:px-5 md:flex-row md:items-center md:justify-between">
          <div>ci-kit by Lior Heber. MIT license.</div>
          <a href={REPO} className="hover:text-paper">
            github.com/liorheber/ci-kit
          </a>
        </div>
      </footer>
    </div>
  );
}
