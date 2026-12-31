// Run separately from the site build. Previews use the same fonts, art and icons as the browser.
import { mkdir } from "node:fs/promises";
import { chromium } from "playwright-core";
import { createServer } from "vite";

const server = await createServer({ server: { host: "127.0.0.1", port: 0, open: false }, logLevel: "error" });
let browser;
try {
  await server.listen();
  const { examplePages } = await server.ssrLoadModule("/src/examples.ts");
  browser = await chromium.launch({ channel: "chrome" });
  const page = await browser.newPage({ viewport: { width: 1200, height: 630 }, reducedMotion: "reduce" });
  await page.goto(server.resolvedUrls.local[0]);
  await page.locator(".hero").waitFor();
  await page.addStyleTag({
    content: `
    .cookie-banner, .header > :not(.brand), .playground, .landscape button { display: none; }
    .hero { height: 630px; padding: 0; }
    .landscape { height: 504px; }
    .wrap { width: 88%; }
    .site-nav .header { height: 166px; }
    .brand { font-size: 44px; gap: 14px; }
    .brand img { width: 58px; }
    .hero-copy { display: grid; height: 555px; padding: 88px 0 0; align-content: center; gap: 36px; }
    .hero-copy h1 { font-size: 88px; line-height: 1.025; letter-spacing: -.04em; }
    .card-suite { display: grid; grid-template-columns: repeat(4, max-content); gap: 12px 15px; }
    .card-suite div { display: flex; align-items: center; gap: 7px; font-size: 17px; font-weight: 620; letter-spacing: -.02em; }
    .card-suite svg { width: 34px; height: 34px; }
    .hero-copy:has(.question) { height: 508px; padding-top: 122px; gap: 22px; }
    .hero-copy h1.question { font-size: 67px; line-height: 1.04; width: 560px; }
    .hero-copy .card-answer { display: block; width: 495px; font-size: 32px; font-weight: 535;
      line-height: 1.25; text-wrap: pretty; letter-spacing: -.025em; color: #1b3753; }
    .hero-copy .card-tool svg { width: 35px; height: 35px; }
    .hero-copy .card-tool { display: flex; gap: 10px; align-items: center; position: absolute;
      top: 67px; left: 294px; font-weight: 640; font-size: 28px; letter-spacing: -.03em; }
  `,
  });
  await page.evaluate(async () => {
    const headline = document.createElement("h1");
    headline.append("Eight CI tools.", document.createElement("br"), "One CLI.");
    const suite = document.createElement("div");
    suite.className = "card-suite";
    for (const tool of document.querySelectorAll(".toolkit .tool")) {
      const item = document.createElement("div");
      item.append(tool.querySelector("svg").cloneNode(true), tool.getAttribute("aria-label"));
      suite.append(item);
    }
    document.querySelector(".hero-copy").replaceChildren(headline, suite);
    await document.fonts.ready;
    await document.querySelector(".landscape img").decode();
  });
  await page.screenshot({ path: "public/og.png" });
  await mkdir("public/share", { recursive: true });
  const { reportCard, report } = await server.ssrLoadModule("/src/research/metadata.ts");
  const { exampleMetadata } = await server.ssrLoadModule("/src/metadata.ts");
  const cards = examplePages.map(example => ({ ...example, image: exampleMetadata(example).image }));
  cards.push({ ...reportCard, tool: { name: "ci-doctor", label: "Research" }, image: report.image });
  const { articles } = await server.ssrLoadModule("/src/learn/catalog.ts");
  for (const { card, tool } of articles) {
    if (card) cards.push({ ...card, tool: { name: tool, label: "Learn" } });
  }
  for (const { image, title, tool, takeaway } of cards) {
    await page.evaluate(
      ({ title, tool, takeaway }) => {
        const hero = document.querySelector(".hero-copy");
        const headline = hero.querySelector("h1");
        headline.className = "question";
        headline.textContent = title;
        headline.style.fontSize = "";
        while (headline.offsetHeight > 234) {
          headline.style.fontSize = parseFloat(getComputedStyle(headline).fontSize) - 1 + "px";
        }
        const label = document.createElement("div");
        label.className = "card-tool";
        label.append(document.querySelector('.tool[data-tool="' + tool.name + '"] svg').cloneNode(true), tool.label);
        const answer = document.createElement("div");
        answer.className = "card-answer";
        answer.textContent = takeaway;
        hero.replaceChildren(headline, label, answer);
      },
      { title, tool, takeaway },
    );
    await page.screenshot({ path: "public" + image, quality: 94 });
  }
} finally {
  await browser?.close();
  await server.close();
}
