import { StrictMode } from "react";
import { renderToString } from "react-dom/server";
import App from "./App";
import { docs, guideTitles, route } from "./docs";
import { examplePages } from "./examples";
import { exampleMetadata, guideBreadcrumbs } from "./metadata";

export const pages = [
  ...examplePages.map(exampleMetadata),
  { path: "/" },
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
      <App path={path} />
    </StrictMode>,
  );
}
