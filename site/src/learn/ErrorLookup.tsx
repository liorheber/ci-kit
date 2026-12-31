import { useRef, useState } from "react";
import { problems, lookup } from "./errorGuide";
import { Arrow } from "../components/Icons";

export function ErrorLookup() {
  const [query, setQuery] = useState("");
  const input = useRef<HTMLTextAreaElement>(null);
  const matches = lookup(query);
  return (
    <div id="error-lookup" className="error-lookup">
      <div className="lookup-header">
        <label htmlFor="error-excerpt">Find a GitHub Actions error</label>
        <button type="button" disabled={!query} onClick={() => { setQuery(""); input.current?.focus(); }}>Clear</button>
      </div>
      <p id="lookup-help">Search by keyword or paste a few redacted lines. This lookup runs in your browser. Remove secrets first.</p>
      <textarea id="error-excerpt" ref={input} rows={2} spellCheck={false} autoComplete="off"
        aria-describedby="lookup-help" autoCapitalize="off" maxLength={4000}
        placeholder="Try “bad object” or choose a sample below" value={query}
        onChange={event => setQuery(event.target.value)} />
      <div className="lookup-samples" role="group" aria-label="Example errors">
        {problems.map(p => (
          <button type="button" key={p.label} onClick={() => setQuery(p.example)}>{p.label}</button>
        ))}
      </div>
      <div role="status" aria-atomic="true">
        {query.length === 4000 && <p>Only the first 4,000 characters are checked.</p>}
        {query.trim() && !matches.length && (
          <p className="lookup-result">No matching entry. Find the first specific error above the exit code or <a href="/docs/ci-doctor#read-the-diagnosis">check the full log offline</a>.</p>
        )}
        {matches.map(p => (
          <div key={p.label} className="lookup-result">
            <strong>{p.title}</strong>
            <p>{p.next}</p>
            <a href={p.link}>{p.action} <Arrow /></a>
          </div>
        ))}
      </div>
      <details>
        <summary>Browse all {problems.length} error examples</summary>
        {problems.map(p => <p key={p.label}><code>{p.example}</code><br /><a href={p.link}>{p.action}</a></p>)}
      </details>
    </div>
  );
}
