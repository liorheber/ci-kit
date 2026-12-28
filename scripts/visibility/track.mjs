import { mkdir, readFile, readdir, writeFile } from "node:fs/promises";
import { homedir } from "node:os";
import { join } from "node:path";
import { pathToFileURL } from "node:url";

const folder = join(homedir(), ".local", "state", "ci-kit", "visibility");
const origin = "https://www.ci-kit.com";
const questions = [
  "How can I diagnose a failed GitHub Actions run from its URL?",
  "How do I tell a flaky test from a failure that needs a code change?",
  "Which tools compare Storybook screenshots locally without a hosted service?",
  "How can I enforce repository-specific rules on changed lines in pull requests?",
  "How do I check npm dependency licenses offline before shipping a commercial app?",
  "How can I review AI-generated code for behavior changes before merging?",
];
const engines = ["ChatGPT", "Claude", "Perplexity", "Google AI search"];

export function template(created = new Date()) {
  return {
    created: created.toISOString(), context: "", site: null,
    metrics: { period: null, google: { clicks: null, impressions: null }, bing: { clicks: null, impressions: null } },
    independentReferences: null,
    answers: engines.flatMap(engine => questions.map(question => ({
      engine, question, mentioned: null, recommended: null, citations: null,
      competitors: null, accuracy: null, notes: "",
    }))),
  };
}

// Inspect only absolute, same-site URLs emitted by ci-kit's static exporter.
export async function checkSite(request = fetch) {
  const get = url => request(url, { redirect: "manual", signal: AbortSignal.timeout(12000) });
  const site = { sitemap: origin + "/sitemap.xml", status: null, pages: [], issues: [] };
  try {
    const response = await get(site.sitemap);
    site.status = response.status;
    if (response.status !== 200) throw Error("Sitemap did not return 200");
    const xml = await response.text();
    const urls = Array.from(xml.matchAll(/<loc>([^<]+)<\/loc>/g), m => m[1].trim());
    if (!urls.includes(origin + "/")) site.issues.push("Homepage missing from sitemap");
    if (urls.length !== new Set(urls).size) site.issues.push("Duplicate sitemap URLs");
    if (urls.length > 200) throw Error("Review sitemap before checking more than 200 entries");
    const pending = Array.from(new Set(urls), url => ({ url, status: null, canonical: null, ok: false }));
    site.pages = [...pending];
    async function worker() {
      while (pending.length) {
        const page = pending.shift();
        try {
          if (new URL(page.url).origin !== origin || !page.url.startsWith(origin + "/"))
            throw Error("Unexpected host");
          const r = await get(page.url);
          page.status = r.status;
          const html = await r.text();
          const tags = html.split("</head>")[0].match(/<link\b[^>]*rel=["']canonical["'][^>]*>/gi) ?? [];
          if (tags.length === 1) page.canonical = tags[0].match(/href=["']([^"']+)["']/i)?.[1] ?? null;
          page.ok = page.status === 200 && page.canonical === page.url;
        } catch (error) {
          page.error = error.message;
        }
      }
    }
    await Promise.all(Array.from({ length: 4 }, worker));
  } catch (error) {
    site.issues.push(error.message);
  }
  return site;
}

export async function save(data, dir = folder) {
  await mkdir(dir, { recursive: true, mode: 0o700 });
  const file = join(dir, data.created.replaceAll(":", "-") + ".json");
  await writeFile(file, JSON.stringify(data, null, 2) + "\n", { flag: "wx", mode: 0o600 });
  return file;
}

const ratio = (values, pass) => {
  const known = values.filter(x => x !== null);
  return known.length ? known.filter(pass).length + "/" + known.length : "unknown";
};

function list(value) {
  if (!Array.isArray(value) || value.some(x => typeof x !== "string" || !x.trim()))
    throw Error("Expected an array of nonempty strings");
  return value;
}

function urls(value) {
  return list(value).map(text => {
    const url = new URL(text);
    if (!["https:", "http:"].includes(url.protocol) || url.username || url.password)
      throw Error("Use public HTTP(S) URLs without credentials");
    return url;
  });
}

function referenceCount(refs) {
  return new Set(urls(refs).map(url => {
    const host = url.hostname.replace(/\.$/, "");
    const path = decodeURIComponent(url.pathname).toLowerCase();
    if (/(^|\.)(ci-kit\.com|liorheber\.com)$/.test(host) ||
        (/^(www\.github\.com|github\.com|raw\.githubusercontent\.com)$/.test(host) &&
         /^\/liorheber\/ci-kit(?:\.git)?(?:\/|$)/.test(path)))
      throw Error("Project-owned pages cannot count as independent references");
    url.hash = "";
    return url.href;
  })).size;
}

function checkMetrics({ period, google, bing }) {
  const counts = [google.clicks, google.impressions, bing.clicks, bing.impressions];
  if (counts.some(n => n !== null && (!Number.isSafeInteger(n) || n < 0)))
    throw Error("Use nonnegative integer counts or null for unmeasured metrics");
  if (period === null && counts.every(n => n === null)) return;
  if (typeof period !== "string" || !/^\d{4}-(0[1-9]|1[0-2])$/.test(period))
    throw Error("Set metrics.period to a valid YYYY-MM when recording search totals");
}

export function summary(data) {
  const lines = [data.created, "Observed answers by engine (unknown entries excluded)"];
  if (data.answers.length !== engines.length * questions.length) throw Error("Unexpected question count");
  for (const engine of engines) {
    const rows = data.answers.filter(r => r.engine === engine);
    if (rows.length !== questions.length || questions.some(q => !rows.some(r => r.question === q)))
      throw Error("Unexpected questions for " + engine);
    for (const r of rows) {
      if (![null, true, false].includes(r.mentioned) || ![null, true, false].includes(r.recommended))
        throw Error("Use true, false or null for mentions and recommendations");
      if (![null, "accurate", "mixed", "inaccurate"].includes(r.accuracy))
        throw Error("Unexpected accuracy label");
      if (r.mentioned !== true && (r.recommended === true || r.accuracy !== null))
        throw Error(engine + " recommendations and accuracy labels require mentioned=true");
      if (r.citations !== null) urls(r.citations);
      if (r.competitors !== null) list(r.competitors);
    }
    const count = (key, pass = Boolean) => ratio(rows.map(r => r[key]), pass);
    lines.push(engine + " | mentions " + count("mentioned") + " | recommendations " + count("recommended") +
      " | cited " + count("citations", x => x.length > 0) + " | accurate " + count("accuracy", x => x === "accurate"));
    const alternatives = new Set(rows.flatMap(r => r.competitors ?? []));
    if (alternatives.size) lines.push("  Other tools: " + [...alternatives].join(", "));
    for (const r of rows.filter(r => r.accuracy && r.accuracy !== "accurate"))
      lines.push("  Check " + r.accuracy + " answer: " + r.question);
  }
  const refs = data.independentReferences;
  lines.push("Independent references: " + (refs === null ? "unknown" : referenceCount(refs)));
  checkMetrics(data.metrics);
  const { period, google, bing } = data.metrics;
  if (period) {
    for (const [source, values] of [["Google", google], ["Bing", bing]]) {
      lines.push(source + " " + period + " | clicks " + (values.clicks ?? "unknown") +
        " | impressions " + (values.impressions ?? "unknown"));
    }
  }
  if (data.site) {
    const { pages, status, issues } = data.site;
    lines.push("Sitemap HTTP " + (status ?? "unknown") + " | 200 and self-canonical " +
      ratio(pages, p => p.ok), ...issues);
    for (const p of pages.filter(p => !p.ok))
      lines.push("  " + p.url + " | " + (p.error ?? ("HTTP " + p.status + " canonical " + p.canonical)));
  } else lines.push("Site checks skipped");
  return lines.join("\n");
}

// Compare only observations with a known value for the same question in both snapshots.
export function compare(current, previous) {
  const lines = ["Change in positive answers (current minus previous, matched questions only)"];
  for (const engine of engines) {
    const rows = snapshot => new Map(snapshot.answers.filter(r => r.engine === engine).map(r => [r.question, r]));
    const now = rows(current);
    const before = rows(previous);
    const delta = (field, positive = Boolean) => {
      let change = 0, pairs = 0;
      for (const question of questions) {
        const a = now.get(question)[field], b = before.get(question)[field];
        if (a === null || b === null) continue;
        pairs++;
        change += Number(positive(a)) - Number(positive(b));
      }
      return pairs ? (change > 0 ? "+" : "") + change + " of " + pairs : "unknown";
    };
    lines.push(engine + " | mentions " + delta("mentioned") + " | recommendations " + delta("recommended") +
      " | cited " + delta("citations", x => x.length > 0) + " | accurate " + delta("accuracy", x => x === "accurate"));
  }
  return lines.join("\n");
}

async function main([command, ...args]) {
  if (command === "start" && (!args.length || (args.length === 1 && args[0] === "--offline"))) {
    const data = template();
    if (!args.length) data.site = await checkSite();
    console.log(await save(data));
  } else if (command === "summary" && args.length <= 2) {
    const files = args.length ? args : (await readdir(folder)).filter(x => x.endsWith(".json")).sort().slice(-2)
      .reverse().map(name => join(folder, name));
    if (!files.length) throw Error("Run start first");
    const data = await Promise.all(files.map(async file => JSON.parse(await readFile(file, "utf8"))));
    const reports = data.map(summary);
    if (data.length === 2) reports.push(compare(data[0], data[1]));
    console.log(reports.join("\n\n"));
  } else throw Error("Usage: node scripts/visibility/track.mjs start [--offline] | summary [current.json] [previous.json]");
}

if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href) {
  main(process.argv.slice(2)).catch(error => {
    console.error(error.message);
    process.exitCode = 1;
  });
}
