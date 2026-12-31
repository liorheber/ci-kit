import { useState } from "react";
import { Content, Outline } from "../components/Docs";
import { Arrow, ToolIcon } from "../components/Icons";
import { matchWords, slug } from "../docs";
import { CopyButton } from "../components/CopyButton";
import { REPO, SITE } from "../data";
import { articles, findArticles, groups, learnPath, matchExcerpt } from "./catalog";
import { articleIcon, linkIcon } from "./EssayIcons";
import { essayMarkdown } from "./essay";
import type { Article } from "./types";
import { ErrorLookup } from "./ErrorLookup";
import "./learn.css";

export function Learn({ path }: { path: string }) {
  const article = articles.find(item => learnPath(item) === path);
  if (article) return <Reader article={article} />;
  return <Library />;
}

function Library() {
  const [query, setQuery] = useState("");
  const matches = findArticles(matchWords(query));
  const results = query.trim() ? [{ id: "results", label: "Search results", articles: matches }] : groups;
  const count = matches.length;
  return (
    <main id="main" className="library">
      <div className="library-intro">
        <div className="wrap">
          <h1>Learn ci-kit</h1>
          <p>Debug a failed run, check a pull request or compare tools. Follow along with real commands and results.</p>
          <label className="library-search">
            <ToolIcon name="search" />
            <input type="search" aria-label="Search Learn" placeholder="Search guides, tools and reports" value={query}
              onChange={e => setQuery(e.target.value)} />
          </label>
        </div>
      </div>
      <div className="wrap library-content">
        <nav aria-label="Learn topics">
          {query.trim() ? (
            <button type="button" onClick={() => setQuery("")}>← All articles</button>
          ) : groups.map(group => <a key={group.id} href={"#" + group.id}>{group.label}</a>)}
          <a href="/data">CI statistics <Arrow /></a>
          <a href="/docs">Command docs <Arrow /></a>
        </nav>
        <div className="library-list">
          <div role="status" className={query.trim() ? "result-count" : "sr-only"}>
            {query.trim() && (count ? count + (count === 1 ? " matching article" : " matching articles") : "No results. Try “GitHub Actions” or “license”.")}
          </div>
          {count > 0 && results.map(group => (
            <section key={group.id} id={group.id}>
              <h2>{group.label}</h2>
              {group.articles.map(item => (
                <a className="learn-link" key={item.slug} href={learnPath(item)}>
                  <ToolIcon name={item.tool} />
                  <span>{item.title}{query.trim() && <small>{matchExcerpt(item, query)}</small>}</span>
                  <Arrow />
                </a>
              ))}
            </section>
          ))}
        </div>
      </div>
    </main>
  );
}

function Reader({ article }: { article: Article }) {
  const group = groups.find(g => g.articles.includes(article))!;
  return (
    <main className="docs reader" id="main">
      <aside className="docs-side">
        <a href="/learn" className="text-link">← All articles</a>
        <nav aria-label={group.label}>
          <strong>{group.label}</strong>
          {group.articles.map(item => (
            <a key={item.slug} href={learnPath(item)} aria-current={article === item ? "page" : undefined}>{item.title}</a>
          ))}
        </nav>
      </aside>
      <article>
        <div className="doc-top"><a href="/learn">Learn</a><span>/</span><a href={"/learn#" + group.id}>{group.label}</a></div>
        <h1>{article.title}</h1>
        <p className="doc-summary">{article.summary}</p>
        <div className="learn-byline"><ToolIcon name={article.tool} /> {article.essay?.author ?? article.byline ?? "ci-kit v0.5.0"} <span>·</span> December 2026</div>
        {article.essay && (
          <>
            <div className="essay-tools">
              <CopyButton label="Copy link" icon={linkIcon} value={SITE + learnPath(article)} />
              <CopyButton label="Copy article" icon={articleIcon} value={essayMarkdown(article)} />
            </div>
            <img className="essay-cover" src={article.essay.cover} alt={article.essay.coverAlt} width="1344" height="756" />
          </>
        )}
        {article.slug === "diagnose-github-actions" && <ErrorLookup />}
        <details className="reader-jump">
          <summary>On this page</summary>
          <nav aria-label="Jump to a section">
            {article.sections.map(section => (
              <a key={section.title} href={"#" + slug(section.title)}>{section.title}</a>
            ))}
          </nav>
        </details>
        {article.essay && (
          <section className="essay-intro">
            {article.essay.intro.map((block, i) => <Content key={i} block={block} />)}
          </section>
        )}
        {article.sections.map(section => (
          <section key={section.title} id={slug(section.title)}>
            <h2><a href={"#" + slug(section.title)}>{section.title}</a></h2>
            {section.blocks.map((block, i) => <Content key={i} block={block} />)}
          </section>
        ))}
        <nav className="doc-pager" aria-label="Further reading">
          <a href={"/docs/" + article.tool}>Command guide <Arrow /></a>
          <a className="next" href={REPO + "/issues/new?template=field-report.md"}>Share a field report <Arrow direction="out" /></a>
        </nav>
      </article>
      <Outline doc={article} />
    </main>
  );
}
