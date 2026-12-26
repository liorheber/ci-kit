import { useState } from "react";
import { INSTALL, QUICKSTART, REPO, SITE, SUPPORT } from "./data";
import { CodeBlock } from "./components/CodeBlock";
import { CopyButton } from "./components/CopyButton";
import { JevLintDemo } from "./components/JevLintDemo";
import { PrBriefDemo } from "./components/PrBriefDemo";
import { VisualDiffDemo } from "./components/VisualDiffDemo";

const INSTALL_TABS = [
  { id: "curl", label: "curl | sh", code: INSTALL.curl },
  { id: "action", label: "GitHub Action", code: INSTALL.action },
  { id: "skill", label: "SKILL.md", code: INSTALL.skill },
  { id: "go", label: "go install", code: INSTALL.go },
] as const;

const START_TABS = [
  { id: "curl", label: "curl | sh", code: QUICKSTART.curl, title: "terminal" },
  { id: "actions", label: "GitHub Action", code: QUICKSTART.actions, title: ".github/workflows/pr-checks.yml" },
  { id: "skill", label: "Agent SKILL.md", code: QUICKSTART.skill, title: "skills/ci-kit/SKILL.md" },
  { id: "go", label: "From source", code: QUICKSTART.go, title: "terminal" },
] as const;

export default function App() {
  const [install, setInstall] = useState<(typeof INSTALL_TABS)[number]["id"]>("curl");
  const [bench, setBench] = useState<"visual" | "lint" | "brief">("visual");
  const [start, setStart] = useState<(typeof START_TABS)[number]["id"]>("curl");
  const installTab = INSTALL_TABS.find((t) => t.id === install) ?? INSTALL_TABS[0];
  const startTab = START_TABS.find((t) => t.id === start) ?? START_TABS[0];

  return (
    <div className="min-h-screen overflow-x-hidden">
      <header className="sticky top-0 z-20 border-b border-line bg-ink/90 backdrop-blur">
        <div className="mx-auto flex max-w-6xl items-center justify-between gap-4 px-4 py-3 sm:px-5">
          <a href="#top" className="display text-xl tracking-tight">
            ci-kit
          </a>
          <nav className="hidden items-center gap-5 text-sm text-mute md:flex">
            <a href="#visual-diff" className="hover:text-paper">visual-diff</a>
            <a href="#jev-lint" className="hover:text-paper">jev-lint</a>
            <a href="#pr-brief" className="hover:text-paper">pr-brief</a>
            <a href="#start" className="hover:text-paper">install</a>
          </nav>
          <a href={REPO} className="rounded-sm bg-paper px-3 py-1.5 text-sm font-medium text-ink">
            GitHub
          </a>
        </div>
      </header>

      <main id="top">
        <section className="mx-auto grid max-w-6xl grid-cols-1 gap-8 px-4 py-10 sm:px-5 lg:grid-cols-[minmax(0,0.86fr)_minmax(0,1.14fr)] lg:py-14">
          <div className="min-w-0">
            <h1 className="display text-[3.1rem] sm:text-7xl lg:text-[5.4rem]">
              Stateless CI
              <br />
              in 19 ms.
            </h1>
            <p className="mt-5 max-w-[38ch] text-base leading-7 text-mute md:text-lg">
              Locally for coding agents. Natively in GitHub Actions. One Go binary. No dashboard.
            </p>
            <p className="mono mt-4 text-[12px] leading-6 text-paper">
              19 ms jev-lint fixture · 0 databases · 66 race specs · 1 binary
            </p>

            <div className="mt-8 instrument rounded-sm p-3">
              <div className="mb-3 flex flex-wrap gap-1.5">
                {INSTALL_TABS.map((tab) => (
                  <button
                    key={tab.id}
                    type="button"
                    onClick={() => setInstall(tab.id)}
                    className={`rounded-sm px-2.5 py-1.5 text-xs ${install === tab.id ? "tab-active" : "hairline text-mute"}`}
                  >
                    {tab.label}
                  </button>
                ))}
              </div>
              <div className="mb-2 flex items-center justify-between gap-3">
                <span className="mono text-[11px] text-mute">one command to start</span>
                <CopyButton value={installTab.code} />
              </div>
              <pre className="mono overflow-x-auto rounded-sm bg-ink p-3 text-[12px] leading-6">{installTab.code}</pre>
            </div>
          </div>

          <div className="min-w-0">
            <div className="mb-2 flex items-baseline justify-between gap-3">
              <span className="mono text-[11px] text-brass">Live fixture</span>
              <span className="text-xs text-mute">Click a command. Drag the curtain.</span>
            </div>
            <div className="mb-3 flex flex-wrap gap-2">
              {(
                [
                  ["visual", "visual-diff"],
                  ["lint", "jev-lint"],
                  ["brief", "pr-brief"],
                ] as const
              ).map(([id, label]) => (
                <button
                  key={id}
                  type="button"
                  onClick={() => setBench(id)}
                  className={`rounded-sm px-3 py-1.5 text-sm ${bench === id ? "bg-signal text-ink" : "hairline text-mute"}`}
                >
                  {label}
                </button>
              ))}
            </div>
            {bench === "visual" ? <VisualDiffDemo compact /> : null}
            {bench === "lint" ? <JevLintDemo compact /> : null}
            {bench === "brief" ? <PrBriefDemo compact /> : null}
          </div>
        </section>

        <VisualDiffDemo />
        <JevLintDemo />
        <PrBriefDemo />

        <section id="buy-build" className="border-t border-line py-16 md:py-24">
          <div className="mx-auto max-w-6xl px-4 sm:px-5">
            <h2 className="display max-w-[14ch] text-4xl md:text-6xl">Buy state. Build the pull request.</h2>
            <div className="mt-12 grid grid-cols-1 md:grid-cols-2">
              <div className="border-t border-line py-6 md:border-r md:pr-10">
                <p className="display text-3xl">Still buy</p>
                <p className="mt-4 max-w-[36ch] text-lg leading-8 text-mute">
                  Error tracking, release-long visual history, identity, billing, and queues. Those products earn their keep by remembering.
                </p>
              </div>
              <div className="border-t border-line py-6 md:pl-10">
                <p className="display text-3xl text-signal">Build here</p>
                <p className="mt-4 max-w-[36ch] text-lg leading-8 text-mute">
                  If the check is already a function of this diff, it belongs next to the code. ci-kit runs it on the runner and writes the result back to the pull request.
                </p>
              </div>
            </div>
          </div>
        </section>

        <section id="start" className="border-t border-line py-16 md:py-24">
          <div className="mx-auto max-w-6xl px-4 sm:px-5">
            <h2 className="display text-4xl md:text-6xl">Install</h2>
            <div className="mt-8 flex flex-wrap gap-2">
              {START_TABS.map((tab) => (
                <button
                  key={tab.id}
                  type="button"
                  onClick={() => setStart(tab.id)}
                  className={`rounded-sm px-3 py-1.5 text-sm ${start === tab.id ? "tab-active" : "hairline text-mute"}`}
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
          <div>ci-kit by Lior Heber. MIT.</div>
          <div className="flex flex-wrap gap-4">
            <a href={SITE} className="hover:text-paper">ci-kit.com</a>
            <a href={REPO} className="hover:text-paper">github.com/liorheber/ci-kit</a>
            <a
              href={SUPPORT}
              target="_blank"
              rel="noopener noreferrer"
              className="hover:text-paper"
            >
              Buy me a coffee
            </a>
          </div>
        </div>
      </footer>
    </div>
  );
}
