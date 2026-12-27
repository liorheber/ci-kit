import { useEffect, useLayoutEffect, useRef, useState, type ReactNode, type RefObject } from "react";
import { docs, matchWords, route, slug, searchDocs, type Block, type Doc } from "../docs";
import { ACTION_REF } from "../data";
import { ReleaseDemo } from "./ReleaseDemo";
import { Arrow, ToolIcon } from "./Icons";
import { LintDemo } from "./LintDemo";
import { MemoryExample } from "./DoctorMemory";
import { PrBriefDemo } from "./PrBriefDemo";
import { VisualDiffDemo } from "./VisualDiffDemo";
import { CodeBlock } from "./CodeBlock";
import { Guide } from "./Guide";
import "./docs.css";

const demos: Record<string, string> = {
  start: "how-it-works",
  "visual-diff": "visual-diff",
  lint: "lint",
  "pr-brief": "pr-brief",
  "ci-doctor": "ci-doctor",
  release: "release",
  configuration: "start",
  cli: "start",
  agents: "start",
};

function rich(text: string) {
  return text.split(/(`[^`]+`|\[[^\]]+\]\([^)]+\))/g).map((part, i) => {
    if (part.startsWith("`")) return <code key={i}>{part.slice(1, -1)}</code>;
    const link = part.match(/^\[(.+)\]\((.+)\)$/);
    return link ? (
      <a key={i} href={link[2]} download={link[2].startsWith("/checkout/") || undefined}>
        {link[1]}
      </a>
    ) : (
      part
    );
  });
}

function Example({ name }: { name: string }) {
  if (name === "ci-doctor") return <MemoryExample />;
  return (
    <figure className="doc-example">
      {name !== "lint" && name !== "release" && (
        <figcaption>
          Sample PR <span>10% loyalty discount</span>
        </figcaption>
      )}
      {name === "visual-diff" && <VisualDiffDemo />}
      {name === "lint" && <LintDemo />}
      {name === "release" && <ReleaseDemo />}
      {name === "pr-brief" && <PrBriefDemo compact />}
    </figure>
  );
}

function Content({ block }: { block: Block }) {
  if (typeof block === "string") return <p>{rich(block)}</p>;
  if ("example" in block) return <Example name={block.example} />;
  if ("report" in block)
    return (
      <details className="doc-report">
        <summary>Inspect the sample JSON</summary>
        <CodeBlock title={block.report.command + ".json"} code={JSON.stringify(block.report, null, 2)} />
      </details>
    );
  if ("code" in block) return <CodeBlock title={block.title} code={block.code} />;
  if ("list" in block)
    return (
      <ol>
        {block.list.map((item) => (
          <li key={item}>{rich(item)}</li>
        ))}
      </ol>
    );
  return (
    <div className="doc-table">
      <table>
        <thead>
          <tr>
            {block.headers.map((item) => (
              <th key={item}>{rich(item)}</th>
            ))}
          </tr>
        </thead>
        <tbody>
          {block.rows.map((row) => (
            <tr key={row[0]}>
              {row.map((cell, i) => (
                <td key={i}>{rich(cell)}</td>
              ))}
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

function DocIcon({ id }: { id: string }) {
  if (id === "visual-diff" || id === "lint" || id === "pr-brief" || id === "ci-doctor" || id === "release")
    return <ToolIcon name={id} />;
  const paths: Record<string, string> = {
    start: "M2 4q4-2 10 1 6-3 10-1v15q-4-2-10 1-6-3-10-1zM12 5v15",
    configuration: "M2 7h5m4 0h11M2 17h11m4 0h5M7 4h4v6H7zM13 14h4v6h-4z",
    cli: "M2 4h20v16H2zM6 9l3 3-3 3m6 0h5",
    agents: "M4 7h16v13H4zM12 3v4M10 3h4M1 12v4m22-4v4M9 12v2m6-2v2",
    search: "M17 10a7 7 0 1 1-14 0 7 7 0 0 1 14 0zM15 15l6 6",
  };
  return (
    <svg
      width="20"
      height="20"
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth="1.8"
      strokeLinejoin="round"
      strokeLinecap="round"
      aria-hidden="true"
    >
      <path d={paths[id]} />
    </svg>
  );
}

function Outline({ doc }: { doc: Doc }) {
  const [active, setActive] = useState("");
  useEffect(() => {
    const headings = doc.sections.map((section) => document.getElementById(slug(section.title))!);
    function update() {
      const atEnd = window.scrollY + innerHeight >= document.documentElement.scrollHeight - 3;
      const last = headings.filter((heading) => atEnd || heading.getBoundingClientRect().top <= 136).at(-1);
      setActive((last ?? headings[0]).id);
    }
    update();
    window.addEventListener("scroll", update);
    return () => window.removeEventListener("scroll", update);
  }, [doc]);
  return (
    <nav className="outline-nav" aria-label="On this page">
      <strong>On this page</strong>
      {doc.sections.map(({ title }) => (
        <a key={title} href={"#" + slug(title)} aria-current={slug(title) === active ? "location" : undefined}>
          {title}
        </a>
      ))}
    </nav>
  );
}

export function Docs({ path, ask, motion }: { path: string; ask: () => void; motion: ReactNode }) {
  const [open, setOpen] = useState(false);
  const doc = docs.find((item) => route(item) === path);
  if (!doc)
    return (
      <main className="wrap missing" id="main">
        <Guide message="I couldn’t find this page." />
        <a className="text-link" href="/docs">
          Browse the docs <Arrow />
        </a>
      </main>
    );
  const index = docs.indexOf(doc);
  const prev = docs[index - 1],
    next = docs[index + 1];
  const demo = demos[doc.id];
  return (
    <main className="docs" id="main">
      <aside className="docs-side">
        <div className="docs-actions">
          <button className="doc-search" onClick={ask}>
            <DocIcon id="search" />
            Search docs <kbd>/</kbd>
          </button>
          <button className="chapters" aria-expanded={open} aria-controls="chapters" onClick={() => setOpen(!open)}>
            Guides <Arrow direction={open ? "up" : "down"} />
          </button>
        </div>
        <nav className={open ? "expanded" : ""} id="chapters" aria-label="Documentation">
          {docs.map((chapter, i) => (
            <div key={chapter.id}>
              {i === 0 && <strong>Overview</strong>}
              {i === 1 && <strong>Tools</strong>}
              {chapter.id === "configuration" && <strong>Reference</strong>}
              <a href={route(chapter)} aria-current={chapter === doc ? "page" : undefined}>
                <DocIcon id={chapter.id} />
                {chapter.title}
              </a>
            </div>
          ))}
        </nav>
      </aside>
      <article>
        <div className="doc-top">
          <a href="/docs">Docs</a>
          <span>/</span>
          {doc.title}
          {motion}
        </div>
        <h1>{doc.title}</h1>
        <p className="doc-summary">{doc.summary}</p>
        <a className="text-link doc-demo" href={"/#" + demo}>
          <svg width="17" height="17" viewBox="0 0 18 18" fill="currentColor" aria-hidden="true">
            <path d="M3 1l13 8-13 8z" />
          </svg>
          {demo === "start"
            ? "Open setup"
            : demo === "how-it-works"
              ? "Watch the walkthrough"
              : "Try the interactive example"}
        </a>
        <Guide topic={doc.id} message={doc.tip} />
        {doc.sections.map(({ title, blocks }) => (
          <section key={title} id={slug(title)}>
            {title === "Weight the evidence" && <span id="ask-a-model-about-a-migration" />}
            <h2>
              <a href={"#" + slug(title)}>{title}</a>
            </h2>
            {blocks.map((block, i) => (
              <Content key={i} block={block} />
            ))}
          </section>
        ))}
        <nav aria-label="Adjacent guides" className="doc-pager">
          {prev && (
            <a href={route(prev)}>
              <span>Previous</span>
              {prev.title}
            </a>
          )}
          {next && (
            <a className="next" href={route(next)}>
              <span>Next</span>
              {next.title} →
            </a>
          )}
        </nav>
      </article>
      <Outline doc={doc} />
    </main>
  );
}

type Question = [question: string, answer: string, label: string, href: string];

const contextual: Record<string, Question> = {
  "ci-doctor": [
    "Can ci-doctor retry a job or fix it for me?",
    "The inline step only reports findings. With explicit permission, the watchdog can retry eligible failures or open a draft PR. It can fix Go formatting automatically. Other fixes need a prepared branch.",
    "Review recovery options",
    "/docs/ci-doctor#authorize-recovery",
  ],
  "visual-diff": [
    "Why did the button fail?",
    "The button moved 36 px right. It accounts for 3,875 of the 3,990 changed pixels. Check its spacing before changing the limit.",
    "See the diff settings",
    "/docs/visual-diff#read-the-diff",
  ],
  lint: [
    "Why did lint report two errors?",
    "Line 2 adds a log and the pricing test stayed unchanged. Remove the log, add tests for members and guests, then commit and rerun with --offline --explain.",
    "Inspect the finding",
    "/docs/lint#follow-a-finding",
  ],
  "pr-brief": [
    "Why review a file I didn’t change?",
    "cart.ts imports price. The unchanged test expects price(20) to return 20. Check who should get the discount, then run the tests.",
    "Read the review plan",
    "/docs/pr-brief#plan-the-review",
  ],
  release: [
    "Why is the release blocked?",
    "PR 184 shortens sessions to seven days. Check auth.ts line 1, confirm the sign-in instructions with the team and include them in a Migration trailer. Rerun the check before sharing the notes.",
    "Resolve a missing migration",
    "/docs/release#resolve-a-blocker",
  ],
  start: [
    "Where should I save the two files?",
    "Put ci-kit.yml in .github/workflows/ and .ci-kit.yml in the repository root. The leading dot matters. The first file runs the workflow and the second tells ci-kit which rules to apply.",
    "Read the setup guide",
    "/docs",
  ],
  cli: [
    "Why did my changes get skipped?",
    "Check that you committed your edits and fetched your base branch. By default, ci-kit compares commits, so it won’t see unsaved or uncommitted changes.",
    "Compare your branch",
    "/docs/cli#compare-your-branch",
  ],
  configuration: [
    "What happens to an existing config?",
    "ci-kit init keeps existing files unless you pass --force. I’d save the starter workflow first and review the detected presets before committing the config.",
    "Choose a config",
    "/docs/configuration#choose-a-config-file",
  ],
};
const questions: Question[] = [
  [
    "What does AI add to CI Doctor?",
    "Rules identify known failures. An optional LLM explains the evidence and suggests a fix. Jev scores retry safety and the need for a code change independently. A disagreement sends the decision to a person.",
    "Choose a provider",
    "/docs/ci-doctor#choose-providers",
  ],
  [
    "Why did my GitHub Actions run fail?",
    "ci-doctor looks for clues in failed steps and recommends a retry, a fix or manual review. With memory enabled, it also shows what happened on similar runs in your repository.",
    "Investigate a sample failure",
    "/#ci-doctor",
  ],
  [
    "Where does CI Doctor keep its memory?",
    "Your repository owns the ci-doctor-history branch. Open its README to browse up to 100 failed steps, including retry outcomes and maintainer notes. Preview age-based cleanup before saving it.",
    "Explore repository memory",
    "/docs/ci-doctor#repository-memory",
  ],
  [
    "Which branch does ci-kit check?",
    `GitHub checks out your pull request. The @${ACTION_REF} in the uses line selects ci-kit’s code. The comparison uses your PR target unless you choose a different base in setup.`,
    "Choose a base branch",
    "/#start",
  ],
  [
    "Which check should I start with?",
    "Start with pr-brief. It uses your Git history to draft a summary and a checklist. Add lint when you know which mistakes you want to catch.",
    "Explore the brief",
    "/#pr-brief",
  ],
  [
    "Do I need an API key?",
    "All five tools work without a model key. GitHub log access and private PR lookups need a GitHub token. You can review a local release range offline.",
    "Try a local rule",
    "/#lint",
  ],
  [
    "How do I catch a UI regression?",
    "Build Storybook for the base branch and the PR. I’ll show you which stories to compare and where the pixels changed. Look at the focus crop to decide if a change was intentional.",
    "Compare screenshots",
    "/#visual-diff",
  ],
  [
    "Can I run this without GitHub?",
    "Yes. Run ci-kit in your local Git repo with a base ref like origin/main. Commit edits first so they appear in the diff.",
    "Install the local CLI",
    "/docs/cli",
  ],
  [
    "Can ci-kit publish my notes?",
    "It can prepare a GitHub draft with explicit permission. You still review the evidence, confirm deployment and decide when to publish.",
    "Check draft permissions",
    "/docs/release#authorize-writes",
  ],
  [
    "Why did my check fail?",
    "Exit 1 can mean a policy finding, visual failure or unsuccessful CI run. For release --check or --draft, look for blockers or an empty selection. Exit 2 means the command failed. Check stderr.",
    "Read the exit codes",
    "/docs/cli#handle-exit-codes",
  ],
  [
    "Can my coding agent use ci-kit?",
    "Yes. Use ci-kit schema to discover commands, then ask for JSON and read the evidence. For release, check quality.ready even if the command exits 0.",
    "Connect an agent",
    "/docs/agents",
  ],
];
export function Help({
  dialog,
  topic,
  onClose,
}: {
  dialog: RefObject<HTMLDialogElement | null>;
  topic?: string;
  onClose: () => void;
}) {
  const [query, setQuery] = useState("");
  const [answer, setAnswer] = useState<Question>();
  const input = useRef<HTMLInputElement>(null);
  const matches = matchWords(query);
  const results = searchDocs(query);
  const featured = contextual[topic ?? ""];
  const suggestions = featured ? [featured, ...questions] : questions;
  const matchingQuestions = suggestions.filter((item) => matches(item[0].toLowerCase()));
  const content = useRef<HTMLDivElement>(null);
  useLayoutEffect(() => {
    content.current!.scrollTop = 0;
  }, [query, answer]);
  const matchesFound = results.length + matchingQuestions.length;
  const message =
    answer?.[1] ??
    (!query.trim()
      ? "I’m your guide to ci-kit. Pick a question or search for a command above."
      : matchesFound
        ? `I found ${matchesFound} ${matchesFound === 1 ? "match" : "matches"}. Pick one below.`
        : "I couldn’t find that in the docs. Try a tool name, flag, or keyword like “Storybook”.");
  function explain(item: Question) {
    setQuery("");
    setAnswer(item);
    input.current?.focus({ preventScroll: true });
  }
  return (
    <dialog
      ref={dialog}
      className="help"
      aria-labelledby="ask-title"
      onClick={(event) => {
        if (event.target === event.currentTarget) dialog.current?.close();
      }}
      onClose={() => {
        setAnswer(undefined);
        setQuery("");
        onClose();
      }}
      onKeyDown={(event) => {
        const links = Array.from(event.currentTarget.querySelectorAll<HTMLElement>(".suggestions :is(a,button)"));
        if (!links.length) return;
        const index = links.indexOf(event.target as HTMLElement);
        if (event.key === "ArrowDown" || event.key === "ArrowUp") {
          event.preventDefault();
          const next = index + (event.key === "ArrowDown" ? 1 : -1);
          (links[next] ?? input.current)?.focus();
        } else if (event.key === "Enter" && event.target === input.current) links[0].click();
      }}
    >
      <div>
        <div className="help-title">
          <h2 id="ask-title">Ask Kit</h2>
          <button onClick={() => dialog.current?.close()} aria-label="Close">
            ×
          </button>
        </div>
        <label className="help-search">
          <DocIcon id="search" />
          <input
            autoFocus
            ref={input}
            type="search"
            placeholder="Search the docs…"
            aria-label="Search the docs"
            value={query}
            onChange={(event) => {
              setAnswer(undefined);
              setQuery(event.target.value);
            }}
          />
        </label>
        <div ref={content} className={answer ? "help-content help-answer" : "help-content"}>
          {answer && <h3>{answer[0]}</h3>}
          <div aria-live="polite">
            <Guide mood={answer ? "guide" : "curious"} message={message} />
          </div>
          {answer ? (
            <>
              <a className="text-link" href={answer[3]} onClick={() => dialog.current?.close()}>
                {answer[2]} <Arrow />
              </a>
              <button
                className="text-link"
                onClick={() => {
                  setAnswer(undefined);
                  input.current?.focus();
                }}
              >
                More questions
              </button>
            </>
          ) : (
            matchesFound > 0 && (
              <div className="suggestions">
                {matchingQuestions.map((item) => (
                  <button key={item[0]} onClick={() => explain(item)}>
                    {item[0]}
                    <Arrow />
                  </button>
                ))}
                {results.map((item) => (
                  <a key={item.href} href={item.href} onClick={() => dialog.current?.close()}>
                    <DocIcon id={item.doc.id} />
                    <span>
                      <small>{item.doc.title}</small>
                      {item.title}
                    </span>
                    <Arrow />
                  </a>
                ))}
              </div>
            )
          )}
        </div>
      </div>
    </dialog>
  );
}
