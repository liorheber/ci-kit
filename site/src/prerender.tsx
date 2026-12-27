import { StrictMode } from "react";
import { renderToString } from "react-dom/server";
import App from "./App";
import { docs } from "./docs";
import { examplePages } from "./examples";

export const pages = [
  ...examplePages.map(({ path, title, description, takeaway }) => ({
    path,
    title: title + " | ci-kit",
    description,
    imageAlt: title + " " + takeaway,
  })),
  { path: "/" },
  ...docs.map(({ id, title, summary }) => ({
    path: id === "start" ? "/docs" : `/docs/${id}`,
    title: `${title} | ci-kit docs`,
    description: summary,
  })),
];

export function render(path: string) {
  return renderToString(
    <StrictMode>
      <App path={path} />
    </StrictMode>,
  );
}
