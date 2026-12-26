import { useEffect, useRef, useState } from "react";
import { COFFEE, REPO } from "./data";
import { CodeBlock } from "./components/CodeBlock";
import { Landscape } from "./components/Landscape";
import { Arrow, Coffee, GitHub, Heart, ToolIcon } from "./components/Icons";
import { JevLintDemo } from "./components/JevLintDemo";
import { PrBriefDemo } from "./components/PrBriefDemo";
import { VisualDiffDemo } from "./components/VisualDiffDemo";
import { Walkthrough } from "./components/Walkthrough";
import { AskKit } from "./components/Guide";
import { Docs, Help } from "./components/Docs";
import { Setup } from "./components/Setup";
import { DoctorDemo } from "./components/DoctorDemo";
import { DOCTOR_OFFLINE } from "./doctor";
import { terminal } from "./workflows";

const tools = [
  { name: "ci-doctor", summary: "Investigate failures and remember fixes", Demo: DoctorDemo },
  { name: "visual-diff", summary: "Compare Storybook screenshots", Demo: VisualDiffDemo },
  { name: "jev-lint", summary: "Check new lines against your rules", Demo: JevLintDemo },
  { name: "pr-brief", summary: "Turn a diff into a review checklist", Demo: PrBriefDemo },
] as const;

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

type Tool = (typeof tools)[number];

function Header({ path, ask, tool }: { path: string; ask: () => void; tool: Tool }) {
  const docs = path.startsWith("/docs");
  const [open, setOpen] = useState(false);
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
    if (!open) return;
    function dismiss(event: PointerEvent) {
      if (!menu.current?.parentElement?.contains(event.target as Node)) setOpen(false);
    }
    document.addEventListener("pointerdown", dismiss);
    return () => document.removeEventListener("pointerdown", dismiss);
  }, [open]);

  const diagnosing = current === "examples" && tool.name === "ci-doctor";
  return (
    <header className={docs || scrolled ? "site-nav solid" : "site-nav"}>
      <div
        className="wrap header"
        onKeyDown={(event) => {
          if (event.key === "Escape" && open) {
            setOpen(false);
            menu.current?.focus();
          }
        }}
        onBlur={(event) => {
          if (!event.currentTarget.contains(event.relatedTarget)) setOpen(false);
        }}
      >
        <Brand />
        <div className="nav-actions">
          <a className="button star" href={REPO} aria-label="Star us on GitHub">
            <GitHub /> Star us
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
          onClick={() => setOpen(!open)}
        >
          <svg viewBox="0 0 24 24" width="24" height="24" stroke="currentColor" strokeWidth="2" aria-hidden="true">
            <path d={open ? "M5 5l14 14M19 5 5 19" : "M2 6h20M2 12h20M2 18h20"} />
          </svg>
        </button>
        <nav id="navigation" aria-label="Main" className={open ? "open" : ""} onClick={() => setOpen(false)}>
          <a href="/#how-it-works" aria-current={current === "how-it-works" ? "location" : undefined}>
            How it works
          </a>
          <a href="/#examples" aria-current={current === "examples" && !diagnosing ? "location" : undefined}>
            Examples
          </a>
          <a href="/#ci-doctor" aria-current={diagnosing ? "location" : undefined}>
            CI Doctor
          </a>
          <a
            href={diagnosing || path === "/docs/ci-doctor" ? "/#start/ci-doctor" : "/#start"}
            aria-current={current === "start" ? "location" : undefined}
          >
            Setup
          </a>
          <a href="/docs" aria-current={docs ? "page" : undefined}>
            Docs
          </a>
          <button onClick={ask}>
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

function Hero() {
  return (
    <section className="hero" aria-label="ci-kit">
      <Landscape />
      <div className="wrap hero-copy">
        <h1>
          CI failed.
          <br />
          Know why.
        </h1>
        <p>
          CI Doctor reads logs and remembers past fixes.
          <br /> See when to retry, fix code or ask for review.
          <br /> Start without a key. Add AI for deeper analysis.
        </p>
        <div className="actions">
          <a className="button primary" href="#ci-doctor">
            Try CI Doctor <Arrow direction="down" />
          </a>
          <a className="button" href="#how-it-works">
            How it works <Arrow />
          </a>
        </div>
      </div>
    </section>
  );
}

function Examples({ tool, setTool }: { tool: Tool; setTool: (item: Tool) => void }) {
  useEffect(() => {
    const update = () => {
      const hash = location.hash === "#examples" ? "#visual-diff" : location.hash;
      const current = tools.find(({ name }) => hash === "#" + name);
      if (current) setTool(current);
    };
    update();
    window.addEventListener("hashchange", update);
    return () => window.removeEventListener("hashchange", update);
  }, [setTool]);
  return (
    <section className="playground">
      <div className="wrap examples" id="examples">
        <span className="anchor" id="tools" />
        {tools.map(({ name }) => (
          <span key={name} className="anchor" id={name} />
        ))}
        <h2>Try the four tools</h2>
        <nav className="toolkit" aria-label="Command examples">
          {tools.map((item) => {
            const { name, summary } = item;
            return (
              <a
                className="tool"
                key={name}
                href={"#" + name}
                aria-current={tool.name === name ? "true" : undefined}
                onClick={(event) => {
                  if (event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return;
                  event.preventDefault();
                  setTool(item);
                  history.replaceState(null, "", "#" + name);
                }}
              >
                <ToolIcon name={name} />
                <span>
                  <b className="mono">{name}</b>
                  <small>{summary}</small>
                </span>
              </a>
            );
          })}
        </nav>
        <div className="demo">
          {tools.map(({ name, Demo }) => (
            <div key={name} hidden={name !== tool.name}>
              <Demo />
            </div>
          ))}
        </div>
        <div className="demo-links">
          <a className="text-link" href={"/docs/" + tool.name}>
            Read the {tool.name} guide <Arrow />
          </a>
          <a className="text-link" href={"#start/" + tool.name}>
            Set up {tool.name} <Arrow direction="down" />
          </a>
        </div>
        <details className="local-run" key={tool.name}>
          <summary>Run locally</summary>
          <p>
            <a href="/docs/cli">Install the CLI</a>, then{" "}
            {tool.name === "ci-doctor"
              ? "try this sample log offline. No token or repository required."
              : "run this from your repo root with committed changes."}
            {tool.name === "visual-diff" &&
              " This dry run lists affected stories in an npm project with a build-storybook script."}
            {tool.name === "jev-lint" && " Save the example rule in .ci-kit.yml first."}
          </p>
          <CodeBlock title="Terminal" code={tool.name === "ci-doctor" ? DOCTOR_OFFLINE : terminal([tool.name])} />
        </details>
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
          I’m <a href="https://liorheber.com">Lior Heber</a>, the developer behind ci-kit.
          <br /> If the toolkit saves you time, you can buy me a coffee.
        </p>
        <CoffeeLink />
      </div>
    </section>
  );
}

export default function App({ path = "/" }: { path?: string }) {
  const isDocs = path.startsWith("/docs");
  const [tool, setTool] = useState<Tool>(tools[0]);
  const [animated, setAnimated] = useState(true);
  const dialog = useRef<HTMLDialogElement>(null);
  const [topic, setTopic] = useState<string>();
  function ask(section?: string) {
    setTopic(section || "overview");
    dialog.current?.showModal();
  }

  useEffect(() => {
    try {
      setAnimated(localStorage.getItem("motion") !== "off");
    } catch {
      /* Storage is optional. */
    }
    const anchor = document.getElementById(location.hash.slice(1));
    anchor?.scrollIntoView({ behavior: "instant" });
    function shortcut(event: KeyboardEvent) {
      if (
        dialog.current?.open ||
        (event.target instanceof HTMLElement && event.target.matches("input, select, textarea, [contenteditable]"))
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
          localStorage.setItem("motion", animated ? "off" : "on");
        } catch {
          /* Session only. */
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
        <Header tool={tool} path={path} ask={() => ask(isDocs ? (path.split("/")[2] ?? "start") : undefined)} />
        {isDocs ? (
          <Docs path={path} ask={() => ask()} motion={control} />
        ) : (
          <main id="main">
            <div className="scene">
              <Hero />
              {control}
            </div>
            <section className="wrap how" id="how-it-works">
              <Walkthrough animated={animated} suspended={!!topic} />
            </section>
            <Examples tool={tool} setTool={setTool} />
            <Setup />
            <Support />
          </main>
        )}
        <footer className="wrap footer-links">
          <Brand />
          <a href="https://liorheber.com">
            liorheber.com <Arrow direction="out" />
          </a>
          <a href={REPO + "/blob/main/LICENSE"}>MIT License</a>
          <a href={REPO}>
            <GitHub /> GitHub
          </a>
          <a href="#top" aria-label="Back to top">
            <Arrow direction="up" />
          </a>
        </footer>
      </AskKit>
      <Help dialog={dialog} topic={topic} onClose={() => setTopic(undefined)} />
    </div>
  );
}
