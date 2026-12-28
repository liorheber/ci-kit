import { mkdir, readFile, writeFile } from "node:fs/promises";
import { join } from "node:path";
import { createServer } from "vite";

const template = await readFile("dist/index.html", "utf8");
const root = '<div id="root"></div>';
if (!template.includes(root)) throw new Error("Expected the empty React root in Vite’s index.html");
const [, origin] = template.match(/<link rel="canonical" href="([^"]+)"/);
const [, homeTitle] = template.match(/<title>([^<]+)<\/title>/);
const [, homeDescription] = template.match(/name="description"\s+content="([^"]+)"/);
const [, homeAlt] = template.match(/property="og:image:alt" content="([^"]+)"/);
const pageUrl = (path) => new URL(path, origin).href;

function escapeHtml(text) {
  return text.replaceAll("&", "&amp;").replaceAll("<", "&lt;").replaceAll(">", "&gt;").replaceAll('"', "&quot;");
}

// Reuse the built template so hashed assets and social tags stay in sync.
function pageTemplate({ path, title, description, imageAlt }) {
  if (path === "/") return template;
  const head =
    path === "/docs/agents"
      ? template.replace("</head>", '<link rel="alternate" type="text/markdown" href="/docs/agents.md" />\n  </head>')
      : template;
  const card = path.startsWith("/examples/") ? path.slice("/examples/".length).replaceAll("/", "-") : "";
  const preview = card
    ? head.replaceAll("/og.png", "/share/" + card + ".jpg").replaceAll(homeAlt, () => escapeHtml(imageAlt))
    : head;
  return preview
    .replaceAll(homeTitle, () => escapeHtml(title))
    .replaceAll(homeDescription, () => escapeHtml(description))
    .replaceAll(`"${origin}"`, `"${pageUrl(path)}"`)
    .replace(/\s*<link rel="preload" [^>]*as="image"[^>]*>/g, "");
}

const server = await createServer({
  appType: "custom",
  cacheDir: "node_modules/.vite-prerender",
  server: { middlewareMode: true, hmr: false, watch: null },
  optimizeDeps: { noDiscovery: true },
});

try {
  const { pages, render } = await server.ssrLoadModule("/src/prerender.tsx");
  for (const page of pages) {
    const directory = join("dist", page.path);
    const html = pageTemplate(page).replace(root, () => `<div id="root">${render(page.path)}</div>`);
    await mkdir(directory, { recursive: true });
    await writeFile(join(directory, "index.html"), html);
    // Serve the same document and canonical metadata for bookmarked legacy fragments.
    if (page.path === "/docs/lint") {
      await mkdir("dist/docs/jev-lint", { recursive: true });
      await writeFile("dist/docs/jev-lint/index.html", html);
      await writeFile("dist/docs/jev-lint.html", html);
    }
    // Vite preview resolves /docs to docs.html and /docs/ to docs/index.html.
    if (page.path !== "/") await writeFile(`${directory}.html`, html);
  }

  const { agentMarkdown } = await server.ssrLoadModule("/src/agents.ts");
  const { ACTION_REF } = await server.ssrLoadModule("/src/data.ts");
  const { docs, route } = await server.ssrLoadModule("/src/docs.ts");
  const guides = docs.map((doc) => `- [${doc.title}](${pageUrl(route(doc))}): ${doc.summary}`);
  await writeFile("dist/docs/agents.md", agentMarkdown(origin));
  await writeFile(
    "dist/llms.txt",
    `# ci-kit

> One CLI for GitHub Actions failures, pull request reviews, dependency licenses and release notes. These guides cover ${ACTION_REF} and source builds for License and Prove.

## For coding agents

- [Read-only checks and prompts](${pageUrl("/docs/agents.md")})

Run \`ci-kit schema <command>\` before parsing reports. Use \`--json\`. Keep stdout on exit 0 or 1. On exit 2 read stderr and check stdout for partial Prove results.

## Guides

${guides.join("\n")}
`,
  );

  const urls = pages.map(({ path }) => `  <url><loc>${pageUrl(path)}</loc></url>`);
  await writeFile(
    "dist/sitemap.xml",
    `<?xml version="1.0" encoding="UTF-8"?>
<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">
${urls.join("\n")}
</urlset>
`,
  );
  console.log(`Prerendered ${pages.length} pages, sitemap.xml, llms.txt and docs/agents.md`);
} finally {
  await server.close();
}
