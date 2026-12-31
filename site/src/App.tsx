import { useCallback, useEffect, useRef, useState } from "react";
import { SpeedInsights } from "@vercel/speed-insights/react";
import { CookieSettings } from "./components/CookieSettings";
import { COFFEE, REPO } from "./data";
import { updateExampleHead } from "./metadata";
import { CodeBlock } from "./components/CodeBlock";
import { Landscape } from "./components/Landscape";
import { Arrow, Coffee, GitHub, Heart, ToolIcon, StatusIcon } from "./components/Icons";
import { LintDemo } from "./components/LintDemo";
import { PrBriefDemo } from "./components/PrBriefDemo";
import { VisualDiffDemo } from "./components/VisualDiffDemo";
import { Walkthrough } from "./components/Walkthrough";
import { AskKit } from "./components/Guide";
import { Learn } from "./learn/Learn";
import { Privacy, privacy } from "./Privacy";
import { Docs, Help } from "./components/Docs";
import { Setup } from "./components/Setup";
import { LicenseDemo } from "./components/LicenseDemo";
import { TestCheckDemo } from "./components/TestCheckDemo";
import { ProveDemo } from "./components/ProveDemo";
import { ReleaseDemo } from "./components/ReleaseDemo";
import { DoctorDemo } from "./components/DoctorDemo";
import { AgentPrompt } from "./components/AgentPrompt";
import { ShareExample } from "./components/ShareExample";
import { examples as tools, examplePages, examplePath, type Tool, type Example } from "./examples";

const demos = {
  "ci-doctor": DoctorDemo,
  "visual-diff": VisualDiffDemo,
  lint: LintDemo,
  "pr-brief": PrBriefDemo,
  prove: ProveDemo,
  "test-check": TestCheckDemo,
  license: LicenseDemo,
  release: ReleaseDemo,
};

function Brand() {
  return (
    <a className="brand" href="/" aria-label="ci-kit home">
      <img src="/favicon.svg" alt="" width="42" height="35" />
      ci-kit
    </a>
  );
}

function CoffeeLink() {
  return (
    <a className="button coffee" href={COFFEE} aria-label="Buy me a coffee" title="Buy me a coffee">
      <Coffee /> Buy me a coffee
    </a>
  );
}

function Header({ path, ask, tool }: { path: string; ask: () => void; tool: Tool }) {
  const docs = path.startsWith("/docs");
  const [open, setOpen] = useState(false);
  const [examplesOpen, setExamplesOpen] = useState(false);
  const examplesButton = useRef<HTMLButtonElement>(null);
  const [scrolled, setScrolled] = useState(false);
  const [current, setCurrent] = useState("");
  const menu = useRef<HTMLButtonElement>(null);
  useEffect(() => {
    const sections = Array.from(document.querySelectorAll<HTMLElement>("#how-it-works, #examples, #start, #support"));
    const update = () => {
      setScrolled(scrollY > 20);
      setCurrent(sections.filter((section) => section.getBoundingClientRect().top < 180).at(-1)?.id ?? "");
    };
    update();
    window.addEventListener("scroll", update);
    return () => window.removeEventListener("scroll", update);
  }, []);

  useEffect(() => {
    if (!open && !examplesOpen) return;
    function dismiss(event: Event) {
      const target = event.target as Node;
      if (!examplesButton.current?.parentElement?.contains(target)) setExamplesOpen(false);
      if (!menu.current?.parentElement?.contains(target)) setOpen(false);
    }
    document.addEventListener("pointerdown", dismiss);
    document.addEventListener("focusin", dismiss);
    return () => {
      document.removeEventListener("pointerdown", dismiss);
      document.removeEventListener("focusin", dismiss);
    };
  }, [open, examplesOpen]);

  function closeNavigation() {
    setExamplesOpen(false);
    setOpen(false);
  }

  return (
    <header className={path !== "/" || scrolled ? "site-nav solid" : "site-nav"}>
      <div
        className="wrap header"
        onKeyDown={(event) => {
          if (event.key !== "Escape") return;
          if (examplesOpen) {
            setExamplesOpen(false);
            examplesButton.current?.focus();
          } else if (open) {
            setOpen(false);
            menu.current?.focus();
          }
        }}
      >
        <Brand />
        <div className="nav-actions">
          <a className="button star" href={REPO} aria-label="Star us on GitHub">
            <GitHub /> <span>GitHub</span>
            <svg
              width="18"
              height="18"
              viewBox="0 0 16 16"
              fill="currentColor"
              aria-hidden="true"
              shapeRendering="crispEdges"
            >
              <path d="M7 0h2v2h1v2h1v1h5v2h-1v1h-1v1h-1v1h-1v2h1v4h-2v-1H9v-1H7v1H5v1H3v-4h1v-2H3V9H2V8H1V7H0V5h5V4h1V2h1z" />
              <path d="M7 4h2v2h5v1h-2v2h-2v2h1v3h-1v-1H9v-1H7v1H6v1H5v-3h1V9H4V7H2V6h5z" fill="#ffd23b" />
            </svg>
          </a>
          <CoffeeLink />
        </div>
        <button
          ref={menu}
          className="menu"
          type="button"
          aria-label="Navigation menu"
          aria-expanded={open}
          aria-controls="navigation"
          onClick={() => (open ? closeNavigation() : setOpen(true))}
        >
          <svg viewBox="0 0 24 24" width="24" height="24" stroke="currentColor" strokeWidth="2" aria-hidden="true">
            <path d={open ? "M5 5l14 14M19 5 5 19" : "M2 6h20M2 12h20M2 18h20"} />
          </svg>
        </button>
        <nav id="navigation" aria-label="Main" className={open ? "open" : ""}>
          <div className="examples-nav">
            <button
              ref={examplesButton}
              aria-current={current === "examples" ? "location" : undefined}
              aria-expanded={examplesOpen}
              aria-controls="example-links"
              onClick={() => setExamplesOpen(!examplesOpen)}
            >
              Examples
              <svg width="14" height="14" viewBox="0 0 16 16" fill="none" aria-hidden="true">
                <path
                  d="m4 6 4 4 4-4"
                  stroke="currentColor"
                  strokeWidth="2"
                  strokeLinecap="round"
                  strokeLinejoin="round"
                />
              </svg>
            </button>
            <div className="example-links" id="example-links" hidden={!examplesOpen}>
              {tools.map(({ name, label, summary }) => (
                <a
                  key={name}
                  href={"/examples/" + name}
                  onClick={closeNavigation}
                  aria-current={current === "examples" && tool.name === name ? "location" : undefined}
                >
                  <ToolIcon name={name} />
                  <span>
                    {label}
                    <small>{summary}</small>
                  </span>
                </a>
              ))}
            </div>
          </div>
          <a
            onClick={closeNavigation}
            href="/#how-it-works"
            aria-current={current === "how-it-works" ? "location" : undefined}
          >
            How it works
          </a>
          <a
            onClick={closeNavigation}
            href={
              "/#start" +
              (path.startsWith("/learn") || path === "/data" ? "" : !docs
                ? "/" + tool.name
                : path === "/docs/agents" ? "/agents" : tools.some((t) => path === "/docs/" + t.name)
                  ? "/" + path.split("/")[2]
                  : "")
            }
            aria-current={current === "start" ? "location" : undefined}
          >
            Setup
          </a>
          <a onClick={closeNavigation} href="/learn" aria-current={path.startsWith("/learn") ? "page" : path === "/data" ? "location" : undefined}>Learn</a>
          <a onClick={closeNavigation} href="/docs" aria-current={docs && path !== "/docs/agents" ? "page" : undefined}>
            Docs
          </a>
          <a onClick={closeNavigation} href="/docs/agents" aria-current={path === "/docs/agents" ? "page" : undefined}>
            For agents
          </a>
          <button
            onClick={() => {
              closeNavigation();
              ask();
            }}
          >
            Ask Kit
            <svg
              width="17"
              height="17"
              viewBox="0 0 20 20"
              fill="none"
              stroke="currentColor"
              strokeWidth="1.65"
              aria-hidden="true"
            >
              <path d="M2 3h16v11h-7l-5 4v-4H2z" strokeLinejoin="round" />
              <path d="M5 8.5h2m2 0h2m2 0h2" />
            </svg>
          </button>
        </nav>
      </div>
    </header>
  );
}

const stories = {
  "ci-doctor": {
    first: "CI failed.", second: "Retry or fix?",
    detail: "Give CI Doctor a run URL for a diagnosis.",
    reply: "Give your agent the run URL too.",
  },
  "visual-diff": {
    first: "Price cut.", second: "Layout bug?",
    detail: "Visual Diff spots a 36-pixel shift at checkout.",
    reply: "Give your agent both PNG paths.",
  },
  lint: {
    first: "New logic.", second: "Same tests?",
    detail: "Lint flags a debug log and a missing test.",
    reply: "Paste into your coding agent.",
  },
  "pr-brief": {
    first: "10% off.", second: "Guests too?",
    detail: "PR Brief traces the discount to its callers.",
    reply: "Paste into your coding agent.",
  },
  prove: {
    first: "Same cart.", second: "New total?",
    detail: "Prove replays one call on two Git commits.",
    reply: "Ask your agent to preview the diff.",
  },
  "test-check": {
    first: "New test.", second: "Can it fail?",
    detail: "Test Check runs new tests on the old code.",
    reply: "Ask your agent to preview the tests.",
  },
  license: {
    first: "New font.", second: "Can we ship?",
    detail: "License checks a font’s commercial terms.",
    reply: "Ask your agent to check local licenses.",
  },
  release: {
    first: "Signed out.", second: "Too soon?",
    detail: "Release flags missing upgrade instructions.",
    reply: "Give your agent the last release tag.",
  },
} satisfies Record<Tool["name"], { first: string; second: string; detail: string; reply: string }>;

function Hero({ example }: { example: Example }) {
  const { tool } = example;
  const story = stories[tool.name];
  const [copiedFor, setCopiedFor] = useState<Tool>();
  const copied = copiedFor === tool;
  useEffect(() => {
    if (!copied) return;
    const timer = window.setTimeout(() => setCopiedFor(undefined), 4200);
    return () => window.clearTimeout(timer);
  }, [copied]);
  useEffect(() => setCopiedFor(undefined), [tool]);

  return (
    <section className="hero" aria-label="ci-kit">
      <Landscape tool={tool} reply={copied ? story.reply : undefined} />
      <div className="wrap hero-copy">
        <h1 key={tool.name}>
          {story.first}
          {tool.name === "ci-doctor" ? <StatusIcon status="failed" /> : <ToolIcon name={tool.name} />}
          <br />
          {story.second}
        </h1>
        <p>
          ci-kit is an open-source CLI for GitHub Actions.<br />
          {story.detail}
        </p>
        <div className="actions">
          <AgentPrompt key={tool.name} tool={tool} copied={copied} onCopy={() => setCopiedFor(tool)} />
          <a className="button" href={example.path.replace("/examples/", "#")}>
            See example <Arrow direction="down" />
          </a>
        </div>
      </div>
    </section>
  );
}

function Examples({
  example,
  setExample,
  standalone,
  advance,
}: {
  advance?: () => void;
  example: Example;
  setExample: (page: Example) => void;
  standalone: boolean;
}) {
  const { tool, caseId, path, title } = example;
  useEffect(() => {
    if (standalone) return;
    function update() {
      const slug = location.hash
        .slice(1)
        .replace(/^jev-lint$/, "lint")
        .replace(/^examples$/, "ci-doctor");
      const page = examplePages.find((item) => item.path === "/examples/" + slug);
      if (page) setExample(page);
    }
    update();
    window.addEventListener("hashchange", update);
    return () => window.removeEventListener("hashchange", update);
  }, [setExample, standalone]);

  function select(url: string) {
    const page = examplePages.find((item) => item.path === url);
    if (!page) return;
    setExample(page);
    history.replaceState(null, "", standalone ? url : url.replace("/examples/", "#"));
    if (standalone) updateExampleHead(page);
  }

  return (
    <section className={standalone ? "playground standalone" : "playground"}>
      <div className="wrap examples" id="examples" data-tool={tool.name}>
        <span className="anchor" id="tools" />
        <span className="anchor" id="jev-lint" />
        {examplePages.map(({ path }) => (
          <span key={path} className="anchor" id={path.slice("/examples/".length)} />
        ))}
        <div className="example-header">
          {standalone ? <h1>{title}</h1> : <h2>{title}</h2>}
          {standalone && <p className="example-answer">{example.takeaway}
            {tool.name === "ci-doctor" && <> <a className="text-link" href="/learn/diagnose-github-actions#error-lookup">Look up your error <Arrow /></a></>}
          </p>}
          <nav className="toolkit" aria-label="Command examples">
            {tools.map((item) => (
              <a
                className="tool"
                data-tool={item.name}
                key={item.name}
                href={examplePath(item)}
                aria-label={item.label}
                title={item.summary}
                onKeyDown={(event) => {
                  if (event.key !== "ArrowLeft" && event.key !== "ArrowRight") return;
                  event.preventDefault();
                  const delta = event.key === "ArrowLeft" ? -1 : 1;
                  const next = (tools.indexOf(item) + delta + tools.length) % tools.length;
                  const link = event.currentTarget.parentElement?.querySelectorAll("a")[next];
                  link?.focus({ preventScroll: true });
                  link?.click();
                }}
                aria-current={tool.name === item.name ? "true" : undefined}
                onClick={(event) => {
                  if (event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return;
                  event.preventDefault();
                  select(examplePath(item));
                }}
              >
                <ToolIcon name={item.name} />
                <span>{item.label}</span>
                {advance && tool.name === item.name && (
                  <span className="rotation" aria-hidden="true" onAnimationEnd={advance} />
                )}
              </a>
            ))}
          </nav>
          <ShareExample key={path} path={path} title={title} />
        </div>
        {standalone && <h2 className="sr-only">{tool.label} example</h2>}
        <div className="demo">
          {tools.map(({ name }) => {
            if (standalone && name !== tool.name) return null;
            const Demo = demos[name];
            return (
              <div key={name} hidden={name !== tool.name}>
                <Demo caseId={caseId} onCaseChange={(id) => select(examplePath(tool, id))} />
              </div>
            );
          })}
        </div>
        <div className="example-next">
          <a className="text-link" href={"/docs/" + tool.name}>
            {tool.label} guide <Arrow />
          </a>
          <a className="button primary setup-tool" href={"/#start/" + tool.name}>
            Set up {tool.label} <Arrow direction={standalone ? "right" : "down"} />
          </a>
          <details className="local-run" key={tool.name}>
            <summary>{tool.name === "ci-doctor" ? "Try offline" : "Run locally"}</summary>
            <p>
              <a href="/docs/cli#install-locally">Install the CLI</a>, then{" "}
              {tool.name === "ci-doctor" ? (
                caseId === "recurring" ? (
                  "try this log in Bash. Without the two failed retries in its history, ci-kit recommends a retry."
                ) : (
                  "run this log in Bash. No token or repository needed."
                )
              ) : tool.name === "prove" ? (
                "preview the commits from your repo root. This runs no project code."
              ) : tool.name === "test-check" ? (
                "list the new tests on your branch. This runs no project code and needs v0.6.0 or later."
              ) : tool.name === "license" ? (
                "check your working tree from the repository root. Review any gaps before relying on the result."
              ) : tool.name === "release" ? (
                "use a checkout with full history and tags. This previews changes since the nearest version tag."
              ) : tool.name === "visual-diff" ? (
                <>
                  save{" "}
                  <a href="/checkout/before.png" download>
                    before.png
                  </a>{" "}
                  and{" "}
                  <a href="/checkout/after.png" download>
                    after.png
                  </a>{" "}
                  in one folder and run the command there.
                </>
              ) : (
                "run this from your repo root with committed changes."
              )}
              {tool.name === "lint" && " Save the starter rules in .ci-kit.yml first."}
            </p>
            <CodeBlock title="Terminal" code={example.localCommand} />
          </details>
        </div>
      </div>
    </section>
  );
}

function Support() {
  return (
    <section className="support" id="support">
      <div className="night" aria-hidden="true">
        <img loading="lazy" src="/fox-night.webp" width="2243" height="701" alt="" />
        <span className="lantern" />
        <span className="sleep">z</span>
        <span className="sleep second">z</span>
      </div>
      <div className="wrap">
        <h2>
          Support ci-kit <Heart />
        </h2>
        <p>
          I’m <a href="https://liorheber.com">Lior Heber</a>. I build and maintain ci-kit.
        </p>
        <CoffeeLink />
      </div>
    </section>
  );
}

export default function App({ path = "/", children }: { path?: string; children?: React.ReactNode }) {
  const isDocs = path.startsWith("/docs");
  const shared = examplePages.find((item) => item.path === path);
  const [example, setExample] = useState(shared ?? examplePages[0]);
  // A shared link or deliberate interaction pins the example. Automatic changes never write history.
  const [rotating, setRotating] = useState(false);
  const [visible, setVisible] = useState(true);
  const choose = useCallback((page: Example) => {
    setRotating(false);
    setExample(page);
  }, []);
  useEffect(() => {
    if (path !== "/" || location.hash || window.scrollY > 60) return;
    setRotating(true);
    const controller = new AbortController();
    const updateVisibility = () => setVisible(!document.hidden);
    updateVisibility();
    document.addEventListener("visibilitychange", updateVisibility, { signal: controller.signal });
    const stop = (event: Event) => {
      if (event.type === "scroll" && window.scrollY <= 60) return;
      if (event.target instanceof Element && event.target.closest(".motion-toggle")) return;
      setRotating(false);
      controller.abort();
    };
    for (const type of ["scroll", "focusin", "pointerdown", "hashchange"]) {
      window.addEventListener(type, stop, { signal: controller.signal });
    }
    return () => controller.abort();
  }, [path]);

  function advance() {
    if (!rotating || document.hidden || window.scrollY > 60) return;
    const next = tools[(tools.indexOf(example.tool) + 1) % tools.length];
    setExample(examplePages.find((page) => page.tool === next)!);
  }

  const [animated, setAnimated] = useState(true);
  const dialog = useRef<HTMLDialogElement>(null);
  const [topic, setTopic] = useState<string>();
  function ask(section?: string) {
    setTopic(section || "overview");
    dialog.current?.showModal();
  }

  useEffect(() => {
    try {
      setAnimated(sessionStorage.getItem("motion") !== "off");
    } catch {
      /* Storage is optional. */
    }
    const anchor = document.getElementById(location.hash.slice(1));
    anchor?.scrollIntoView({ behavior: "instant" });
    function shortcut(event: KeyboardEvent) {
      if (
        document.querySelector("dialog[open]") ||
        (event.target instanceof HTMLElement &&
          event.target.matches("input, [role=combobox], [role=option], textarea, [contenteditable]"))
      )
        return;
      if (event.key === "/" || ((event.metaKey || event.ctrlKey) && event.key === "k")) {
        event.preventDefault();
        ask();
      }
    }
    window.addEventListener("keydown", shortcut);
    return () => window.removeEventListener("keydown", shortcut);
  }, []);

  const control = (
    <button
      type="button"
      className="motion-toggle"
      onClick={() => {
        setAnimated(!animated);
        try {
          sessionStorage.setItem("motion", animated ? "off" : "on");
        } catch {
          /* This page only. */
        }
      }}
      aria-label={animated ? "Pause animations" : "Play animations"}
      title={animated ? "Pause animations" : "Play animations"}
    >
      <svg aria-hidden="true" width="18" height="18" viewBox="0 0 18 18" fill="currentColor">
        <path d={animated ? "M4 3h4v12H4zm6 0h4v12h-4z" : "M4 2h2v1h2v1h2v2h2v1h2v1h2v2h-2v1h-2v1h-2v2H8v1H6v1H4z"} />
      </svg>
      {isDocs && (animated ? "Pause motion" : "Play motion")}
    </button>
  );

  return (
    <div className={animated ? "animated" : undefined} id="top">
      <a href="#main" className="skip">
        Skip to content
      </a>
      <AskKit value={ask}>
        <Header tool={example.tool} path={path} ask={() => ask(isDocs ? (path.split("/")[2] ?? "start") : undefined)} />
        {children ?? (isDocs ? (
          <Docs path={path} ask={() => ask()} motion={control} />
        ) : path.startsWith("/learn") ? (
          <Learn path={path} />
        ) : path === privacy.path ? (
          <Privacy />
        ) : shared ? (
          <main id="main">
            <Examples example={example} setExample={setExample} standalone />
          </main>
        ) : (
          <main id="main">
            <div className="scene">
              <Hero example={example} />
              {control}
            </div>
            <Examples
              example={example}
              setExample={choose}
              standalone={false}
              advance={rotating && animated && visible ? advance : undefined}
            />
            <section className="wrap how" id="how-it-works">
              <Walkthrough
                key={example.tool.name}
                startWithFailure={example.tool.name === "ci-doctor"}
                animated={animated}
                suspended={!!topic}
              />
            </section>
            <Setup preferredTool={example.tool.name} />
            <Support />
          </main>
        ))}
        <footer className="wrap footer-links">
          <Brand />
          <a href="/data">CI statistics</a>
          <a href="/privacy">Privacy</a>
          <CookieSettings />
          <a href="https://liorheber.com">
            liorheber.com <Arrow direction="out" />
          </a>
          <a href={REPO + "/blob/main/LICENSE"}>MIT License</a>
          <a href={REPO}>
            <GitHub /> <span>GitHub</span>
          </a>
          <a href="#top" aria-label="Back to top">
            <Arrow direction="up" />
          </a>
        </footer>
      </AskKit>
      <Help dialog={dialog} topic={topic} onClose={() => setTopic(undefined)} />
      <SpeedInsights />
    </div>
  );
}
