import { SITE, REPO } from "../data";
import { download, finding, latest, months } from "./metrics";

// Keep the preview evergreen. Monthly counts come from the current page description.
export const reportCard = {
  title: "How often do failed runs pass on retry?",
  takeaway: "Monthly GitHub Actions data from public pull requests.",
};

export const report = {
  path: "/data",
  title: "GitHub Actions failure rates and rerun statistics | ci-kit",
  description: finding(latest),
  image: "/share/actions-data.jpg",
  imageAlt: reportCard.title + " " + reportCard.takeaway,
  structuredData: {
    "@context": "https://schema.org",
    "@type": "Dataset",
    name: "GitHub Actions failures and reruns in public pull requests",
    description: "Monthly samples of public pull request workflow runs with first and final outcomes. " + finding(latest),
    url: SITE + "/data",
    creator: { "@type": "Organization", name: "ci-kit", url: SITE + "/" },
    isAccessibleForFree: true,
    dateModified: latest.collectedAt.slice(0, 10),
    measurementTechnique: REPO + "/tree/main/scripts/actions-data",
    isBasedOn: "https://docs.github.com/en/rest/actions/workflow-runs",
    distribution: months.flatMap(({month}) => (["json", "csv"] as const).map(ext => ({
      "@type": "DataDownload",
      name: month + " workflow statistics (" + ext.toUpperCase() + ")",
      contentUrl: SITE + download(month, ext),
      encodingFormat: ext === "csv" ? "text/csv" : "application/json",
    }))),
  },
};
