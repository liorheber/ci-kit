import { ACTION_REF, RELEASE, REPO, SITE } from "./data";
import type { Example } from "./examples";

const home = { name: "ci-kit", path: "/" };
const docs = { name: "Docs", path: "/docs" };

function breadcrumbs(items: (typeof home)[]) {
  return {
    "@context": "https://schema.org",
    "@type": "BreadcrumbList",
    itemListElement: items.map(({ name, path }, i) => ({
      "@type": "ListItem", position: i + 1, name, item: SITE + path,
    })),
  };
}

export function guideBreadcrumbs(path: string, name: string) {
  return breadcrumbs(path === docs.path ? [home, docs] : [home, docs, { name, path }]);
}

export function software(description: string) {
  return {
    "@context": "https://schema.org",
    "@type": "SoftwareApplication",
    name: "ci-kit",
    url: SITE + "/",
    description,
    applicationCategory: "DeveloperApplication",
    operatingSystem: "Linux, macOS, Windows",
    softwareVersion: ACTION_REF,
    license: REPO + "/blob/main/LICENSE",
    downloadUrl: RELEASE,
    sameAs: REPO,
    author: { "@type": "Person", name: "Lior Heber", url: "https://liorheber.com/" },
    isAccessibleForFree: true,
  };
}

export function exampleMetadata({ path, title, searchTitle, description, takeaway, tool }: Example) {
  return {
    path,
    title: searchTitle + " | ci-kit",
    description,
    image: "/share/" + path.slice("/examples/".length).replaceAll("/", "-") + ".jpg",
    imageAlt: title + " " + takeaway,
    structuredData: breadcrumbs([home, docs, { name: tool.label, path: "/docs/" + tool.name }, { name: title, path }]),
  };
}

// Standalone demos change URL without a page load. Keep the head equivalent to a direct request.
export function updateExampleHead(example: Example) {
  const page = exampleMetadata(example);
  document.title = page.title;
  document.querySelector('link[rel="canonical"]')?.setAttribute("href", SITE + page.path);
  document.querySelector('meta[property="og:url"]')?.setAttribute("content", SITE + page.path);
  document.querySelector('meta[name="description"]')?.setAttribute("content", page.description);
  for (const [name, value] of Object.entries({
    title: page.title, description: page.description, image: SITE + page.image, "image:alt": page.imageAlt,
  })) {
    for (const tag of document.querySelectorAll(`meta[property="og:${name}"], meta[name="twitter:${name}"]`))
      tag.setAttribute("content", value);
  }
  const schema = document.querySelector('script[type="application/ld+json"]');
  if (schema) schema.textContent = JSON.stringify(page.structuredData);
}

export function pageBreadcrumbs(path: string, name: string) {
  return breadcrumbs([home, { name, path }]);
}

export function learnBreadcrumbs(path: string, name: string) {
  const learn = { name: "Learn", path: "/learn" };
  return breadcrumbs(path === learn.path ? [home, learn] : [home, learn, { name, path }]);
}
