import { findArticles, learnPath } from "../learn/catalog";
import { useEffect, useLayoutEffect, useRef, useState, type ReactNode, type RefObject } from "react";
import { docs, matchWords, route, slug, searchDocs, type Block, type Doc } from "../docs";
import { ACTION_REF } from "../data";
import { ReleaseDemo } from "./ReleaseDemo";
import { Arrow, Terminal, ToolIcon } from "./Icons";
import { LintDemo } from "./LintDemo";
import { MemoryExample } from "./DoctorMemory";
import { LicenseDemo } from "./LicenseDemo";
import { TestCheckDemo } from "./TestCheckDemo";
import { ProveDemo } from "./ProveDemo";
import { PrBriefDemo } from "./PrBriefDemo";
import { VisualDiffDemo } from "./VisualDiffDemo";
import { CodeBlock } from "./CodeBlock";
import { Guide } from "./Guide";
import "./docs.css";

const demos: Record<string, [href: string, label: string]> = {
  start: ["/#start", "Open workflow setup"],
  "visual-diff": ["/examples/visual-diff", "Compare checkout screenshots"],
  lint: ["/examples/lint", "Fix two checkout lint findings"],
  "pr-brief": ["/examples/pr-brief", "Trace a discount to its callers"],
  "ci-doctor": ["/examples/ci-doctor", "Diagnose an npm registry outage"],
  prove: ["/examples/prove", "Replay a price calculation"],
  "test-check": ["/examples/test-check", "Try three new tests"],
  license: ["/examples/license", "Compare three font licenses"],
  release: ["/examples/release", "Review a session timeout change"],
  configuration: ["/#start", "Customize the workflow"],
  cli: ["/#start/cli", "Choose local checks"],
  agents: ["/#start/agents", "Build a review prompt"],
};

function rich(text: string) {
  return text.split(/(`[^`]+`|\*\*[^*]+\*\*|\[[^\]]+\]\([^)]+\))/g).map((part, i) => {
    if (part.startsWith("`")) return <code key={i}>{part.slice(1, -1)}</code>;
    if (part.startsWith("**")) return <strong key={i}>{part.slice(2, -2)}</strong>;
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
      {name !== "test-check" && name !== "license" && name !== "lint" && name !== "release" && (
        <figcaption>
          Sample PR <span>10% loyalty discount</span>
        </figcaption>
      )}
      {name === "visual-diff" && <VisualDiffDemo />}
      {name === "lint" && <LintDemo />}
      {name === "prove" && <ProveDemo />}
      {name === "test-check" && <TestCheckDemo />}
      {name === "license" && <LicenseDemo />}
      {name === "release" && <ReleaseDemo />}
      {name === "pr-brief" && <PrBriefDemo compact />}
    </figure>
  );
}

export function Content({ block }: { block: Block }) {
  if (typeof block === "string") return <p>{rich(block)}</p>;
  if ("example" in block) return <Example name={block.example} />;
  if ("image" in block)
    return <img className="doc-image" src={block.image} alt={block.alt} width={block.width} height={block.height} loading="lazy" />;
  if ("report" in block)
    return (
      <details className="doc-report">
        <summary>Inspect the sample JSON</summary>
        <CodeBlock title={block.report.command + ".json"} code={JSON.stringify(block.report, null, 2)} />
      </details>
    );
  if ("code" in block) {
    const snippet = <CodeBlock title={block.title} code={block.code} />;
    return block.disclosure ? (
      <details className="doc-report">
        <summary>{block.disclosure}</summary>
        {snippet}
      </details>
    ) : snippet;
  }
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
              <th scope="col" key={item}>{rich(item)}</th>
            ))}
          </tr>
        </thead>
        <tbody>
          {block.rows.map((row) => (
            <tr key={row[0]}>
              {row.map((cell, i) => (
                <td key={i} data-label={block.headers[i]}>{rich(cell)}</td>
              ))}
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

function DocIcon({ id }: { id: string }) {
  if (id === "cli") return <Terminal />;
  if (id === "visual-diff" || id === "lint" || id === "pr-brief" || id === "ci-doctor" ||
      id === "test-check" || id === "license" || id === "prove" || id === "release" || id === "start" || id === "agents" || id === "configuration")
    return <ToolIcon name={id} />;
  return <ToolIcon name="search" />;
}

export function Outline({ doc }: { doc: Pick<Doc, "sections"> }) {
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
  const [href, label] = demos[doc.id];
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
        <a className="text-link doc-demo" href={href}>
          <svg width="17" height="17" viewBox="0 0 18 18" fill="currentColor" aria-hidden="true">
            <path d="M3 1l13 8-13 8z" />
          </svg>
          {label}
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
  "test-check": [
    "Is a test bad if it already passed?",
    "Not always. It may protect behavior you want to keep. It just can’t show that this change works. Assert what changed, or add a test-check: allow comment with the reason.",
    "Keep a test that passes on both",
    "/docs/test-check#keep-a-test-that-passes-on-both",
  ],
  license: [
    "Why does a license need review?",
    "A missing license or an unanswered requirement needs a person to check the terms. Inspect the dependency’s source and the report gaps. Use --strict to block unresolved reviews in CI.",
    "Read the license report",
    "/docs/license#read-the-json",
  ],
  prove: [
    "Does the new total mean the discount is wrong?",
    "The same call dropped from $20 to $18. Check whether guests can reach it. The report tells you what changed, and the caller tells you who is affected.",
    "Read the comparison",
    "/docs/prove#read-the-json",
  ],
  release: [
    "Why is the release blocked?",
    "PR 184 shortens sessions to seven days. Check auth.ts line 1, confirm the sign-in instructions with the team and include them in a Migration trailer. Rerun the check before sharing the notes.",
    "Resolve a missing migration",
    "/docs/release#resolve-a-blocker",
  ],
  start: [
    "Where do I save the workflow?",
    "Commit .github/workflows/ci-kit.yml and open a pull request. PR Brief and Lint review the changes. Release previews notes in parallel. CI Doctor diagnoses failures.",
    "Copy the workflow",
    "/#start",
  ],
  cli: [
    "Why is the setup preview missing?",
    "Install ci-kit v0.5.0 or later, then run ci-kit init --dry-run --json in your target repository to preview setup.",
    "Check your CLI version",
    "/docs/cli#initialize-a-repository",
  ],
  agents: [
    "How can my agent set up ci-kit?",
    "Use the setup prompt in your target repository. It asks the agent to inspect existing CI, keep model calls off, merge missing checks and verify a real committed diff.",
    "Get the setup prompt",
    "/#start/agents",
  ],
  configuration: [
    "What happens to an existing config?",
    "The one-file workflow uses your checked-in policy. The CLI preserves legacy policies and custom workflows. Preview its plan before making changes.",
    "Choose a config",
    "/docs/configuration#choose-a-config-file",
  ],
};
const questions: Question[] = [
  [
    "How do I get PR checks without an API key?",
    "Copy the default workflow into .github/workflows/ci-kit.yml and open a pull request. You get a review plan, lint checks, release notes and a diagnosis on failure. No separate policy file is required.",
    "Copy the workflow",
    "/#start",
  ],
  [
    "Can I use existing GitHub secrets?",
    "Turn on “Use AI on trusted PRs” to let Actions choose the first available key for each role. Missing roles are skipped. Review data sharing and possible charges before enabling it.",
    "See the provider order",
    "/docs#how-providers-are-chosen",
  ],
  [
    "What happens on forks and Dependabot PRs?",
    "The standard workflows run PR Brief and Lint locally on the runner. Fork and Dependabot PRs receive no model keys or comment writes.",
    "Review permissions",
    "/docs#control-comment-writes",
  ],
  [
    "Why did my changes get skipped?",
    "Check that you committed your edits and fetched your base branch. By default, ci-kit compares commits, so it won’t see unsaved or uncommitted changes.",
    "Compare your branch",
    "/docs/cli#compare-your-branch",
  ],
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
    "/examples/ci-doctor",
  ],
  [
    "Where does CI Doctor keep its memory?",
    "Your repository owns the ci-doctor-history branch. Open its README to browse up to 100 failed steps, including retry outcomes and maintainer notes. Preview age-based cleanup before saving it.",
    "Explore repository memory",
    "/docs/ci-doctor#repository-memory",
  ],
  [
    "Which branch does ci-kit check?",
    `The workflow compares committed changes against your PR target. The pinned action commits select the action code and version selects the ${ACTION_REF} binary. Use Customize to change the base.`,
    "Choose a base branch",
    "/#start",
  ],
  [
    "Which check should I start with?",
    "Read the PR Brief plan, Lint findings and Release preview. If a check fails, open the job summary for CI Doctor’s diagnosis.",
    "See the first run",
    "/docs#add-the-workflow",
  ],
  [
    "Do I need an API key?",
    "All eight tools work without a model key. GitHub log access and private PR lookups need a GitHub token. You can review a local release range offline.",
    "Try a local rule",
    "/examples/lint",
  ],
  [
    "How do I catch a UI regression?",
    "Build Storybook for the base branch and the PR. I’ll show you which stories to compare and where the pixels changed. Look at the focus crop to decide if a change was intentional.",
    "Compare screenshots",
    "/examples/visual-diff",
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
    "Yes. Copy the setup prompt to add missing checks. For ongoing reviews, use the separate instructions to inspect each report without duplicating jobs.",
    "Set up an agent",
    "/docs/agents#copy-a-setup-prompt",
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
  const lessons = query.trim() ? findArticles(matches) : [];
  const featured = contextual[topic ?? ""];
  const suggestions = featured ? [featured, ...questions] : questions;
  const matchingQuestions = suggestions.filter((item) => matches(item[0].toLowerCase()));
  const content = useRef<HTMLDivElement>(null);
  useLayoutEffect(() => {
    content.current!.scrollTop = 0;
  }, [query, answer]);
  const matchesFound = results.length + matchingQuestions.length + lessons.length;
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
          <button className="dialog-close" onClick={() => dialog.current?.close()} aria-label="Close">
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
                {lessons.map(item => (
                  <a key={item.slug} href={learnPath(item)} onClick={() => dialog.current?.close()}>
                    <ToolIcon name={item.tool} />
                    <span><small>Learn</small>{item.title}</span>
                    <Arrow />
                  </a>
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
