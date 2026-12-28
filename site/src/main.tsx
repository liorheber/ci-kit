import { StrictMode } from "react";
import { createRoot, hydrateRoot } from "react-dom/client";
import "@fontsource-variable/geist";
import "@fontsource-variable/geist-mono";
import "./index.css";
import "./research/research.css";
import App from "./App";

const root = document.getElementById("root")!;
const path =
  window.location.pathname
    .replace(/^\/docs\/jev-lint(?=\/|\.|$)/, "/docs/lint")
    .replace(/(?:\/index)?\.html$/, "")
    .replace(/\/+$/, "") || "/";
const Research = path === "/data" ? (await import("./research/Research")).Research : null;
const app = (
  <StrictMode>
    <App path={path}>{Research && <Research />}</App>
  </StrictMode>
);

if (root.hasChildNodes()) {
  hydrateRoot(root, app);
} else {
  createRoot(root).render(app);
}
