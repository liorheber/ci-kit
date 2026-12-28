import { Content } from "./components/Docs";
import { slug, type Block } from "./docs";

export const privacy = {
  path: "/privacy",
  title: "Privacy",
  summary: "ci-kit.com uses no cookies and shows no ads. I count page views only with your permission. Vercel processes basic request data to deliver and protect the site.",
};

const sections: { title: string; blocks: Block[] }[] = [
  {
    title: "Who is responsible",
    blocks: [
      "Lior Heber runs ci-kit.com and is the data controller for it. For any privacy question or request, use the [contact form on liorheber.com](https://liorheber.com/#contact). Please keep personal details out of public GitHub issues.",
    ],
  },
  {
    title: "What happens when you visit",
    blocks: [
      "Your browser sends the site’s host, Vercel, your IP address, the page you asked for, the time and your browser details. Vercel also estimates your city and country from your IP address. This is needed to send you the page, keep the site secure and fix faults. The legal basis is my legitimate interest in running a working, secure site (GDPR Article 6(1)(f)).",
      "You don’t have to give any other information. I don’t build profiles, make automated decisions about you or sell your data.",
      "Search, Ask Kit, the examples and the setup tools run in your browser. I don’t collect form inputs or search terms through analytics.",
      "If you pause or play animations, the site remembers that choice in your browser’s session storage until you close the tab. It isn’t sent anywhere.",
    ],
  },
  {
    title: "Optional analytics",
    blocks: [
      "If you choose Allow, I use [Vercel Web Analytics](https://vercel.com/docs/analytics/privacy-policy) to count visits and see which pages are useful. The legal basis is your consent (GDPR Article 6(1)(a)). You can use the whole site without it.",
      "Vercel processes the page path, visit time, referring site, approximate location, browser and device details. I strip query strings and fragments from the page URL in analytics events. Vercel counts visitors using a site-specific hash that resets daily. It uses no analytics cookies.",
      "This browser remembers Allow or Decline and the time of your choice in local storage for 180 days. Clearing site data resets it. Closing the banner leaves your current choice unchanged. Analytics is off by default.",
      "To change your mind, open Cookie settings in the footer of any page. Choose Decline to stop future analytics immediately. Withdrawing consent doesn’t affect the lawfulness of earlier processing. Vercel’s [reporting window](https://vercel.com/docs/analytics/limits-and-pricing) ranges from 1 to 24 months depending on the plan. Vercel may keep aggregate data longer.",
    ],
  },
  {
    title: "Who receives the data and for how long",
    blocks: [
      "Vercel Inc., in the United States, hosts the site for me under its [data processing addendum](https://vercel.com/legal/dpa). It also uses some service data for its own purposes as a separate controller, as its [privacy notice](https://vercel.com/legal/privacy) explains. Vercel says it follows the EU-US Data Privacy Framework, its UK extension and the Swiss-US framework, and uses standard contractual clauses for transfers. Ask me if you want a copy of the safeguards.",
      "I can see recent request logs, normally for one day. They show the page, time and browser. I don’t export them. Vercel keeps its own records for as long as its notice describes.",
      "If you contact me, I use your message and contact details to reply, based on my legitimate interest in answering you. They stay in my email until I delete them. Ask and I’ll delete them sooner, unless the law requires me to keep them. The [liorheber.com privacy notice](https://liorheber.com/privacy) covers the form itself.",
    ],
  },
  {
    title: "Links to other sites",
    blocks: [
      "GitHub, Buy Me a Coffee, liorheber.com and other linked sites have their own privacy practices. The site doesn’t load anything from them. They receive data only if you follow a link.",
    ],
  },
  {
    title: "The ci-kit command-line tool",
    blocks: [
      "The tool sends no usage data to me. Some commands contact GitHub to download files, read runs or post comments. Model checks send data to the provider you set up. Lint can do this when your policy has decision rules and a matching key is available. Use `--offline` to prevent model calls. The [configuration guide](/docs/configuration) covers providers and keys.",
    ],
  },
  {
    title: "Your rights",
    blocks: [
      "Under the GDPR and similar laws, you can ask for access to your personal data, a copy of it, or for it to be corrected, deleted or restricted. You can also object to its use. These requests are free. I may need more details to find data about you, since I can’t normally identify a visitor from the request logs.",
      "You can also complain to the data protection authority where you live or work. The European Data Protection Board [lists the EU authorities](https://www.edpb.europa.eu/about-edpb/about-edpb/members_en).",
    ],
  },
];

export function Privacy() {
  return (
    <main className="docs privacy" id="main">
      <article>
        <h1>{privacy.title}</h1>
        <p className="doc-summary">{privacy.summary}</p>
        <p className="privacy-date">Last updated December 28, 2026</p>
        {sections.map(({ title, blocks }) => (
          <section key={title} id={slug(title)}>
            <h2><a href={"#" + slug(title)}>{title}</a></h2>
            {blocks.map((block, i) => <Content key={i} block={block} />)}
          </section>
        ))}
      </article>
    </main>
  );
}
