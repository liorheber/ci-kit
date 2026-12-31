import { articles, learnPath, learnSummary } from "./learn/catalog";
import { privacy } from "./Privacy";
import { Research } from "./research/Research";
import { report } from "./research/metadata";
import { StrictMode } from "react";
import { renderToString } from "react-dom/server";
import App from "./App";
import { docs, guideTitles, route } from "./docs";
import { examplePages } from "./examples";
import { exampleMetadata, guideBreadcrumbs, learnBreadcrumbs, pageBreadcrumbs } from "./metadata";

export const pages = [
  ...examplePages.map(exampleMetadata),
  { path: "/" },
  report,
  { path: privacy.path, title: "Privacy | ci-kit", description: privacy.summary,
    structuredData: pageBreadcrumbs(privacy.path, privacy.title) },
  { path: "/learn", title: "CI tutorials, tool comparisons and field reports | ci-kit", description: learnSummary,
    structuredData: learnBreadcrumbs("/learn", "Learn") },
  ...articles.map(article => ({
    path: learnPath(article),
    title: (article.searchTitle ?? article.title) + " | ci-kit",
    description: article.summary,
    ...(article.card && { image: article.card.image, imageAlt: article.card.title + " " + article.card.takeaway }),
    ...(article.essay && { image: article.essay.share, imageAlt: article.essay.coverAlt }),
    structuredData: learnBreadcrumbs(learnPath(article), article.title),
  })),
  ...docs.map((doc) => ({
    path: route(doc),
    title: `${guideTitles[doc.id]} | ci-kit`,
    description: doc.summary,
    structuredData: guideBreadcrumbs(route(doc), doc.title),
  })),
];

export function render(path: string) {
  return renderToString(
    <StrictMode>
      <App path={path}>{path === report.path ? <Research /> : null}</App>
    </StrictMode>,
  );
}
