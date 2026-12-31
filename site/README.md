# ci-kit site

[ci-kit.com](https://www.ci-kit.com) is a static React site built with Vite, TypeScript and Tailwind. The homepage, twelve command guides, twelve shareable examples, the Learn library and the [public workflow report](https://www.ci-kit.com/data) are prerendered. Search, Ask Kit, examples and workflow downloads run in the browser.

## Develop and test

Run these commands from `site/`.

```bash
npm ci
npm run dev
```

`npm test` builds the site, checks the exported routes and fragments, and compares both starter workflows with the repository templates. Run tests in the repository checkout so the parity check can read `../internal/initcmd/templates/`. The production build uses bundled files and needs no GitHub connection. Use `npm run preview` to inspect the production output.

## Monthly research

The [collector](../scripts/actions-data/README.md) stores monthly aggregate counts under `src/research/snapshots/`. The production build renders the newest report at `/data` and all dated citations at `/data#YYYY-MM`. It also writes CSV and JSON files under `/reports/actions/` and includes each download in the Dataset metadata. Keep published snapshots intact. The report does not require analytics, a database or access to a GitHub account at page load.

## Update the site

- Edit the guides in `src/docs.ts`. The article headings also feed the section navigation and local search.
- The default setup at `/#start` copies one file to `.github/workflows/ci-kit.yml`. Its ZIP contains only that file. The optional AI switch changes the contents and keeps the destination. PR Brief runs before Lint, which uses the checked-in policy or five temporary presets. A parallel read-only job previews release notes. Both jobs end with CI Doctor on failure. The AI switch applies only to PR Brief and Lint by default. Both templates keep fork and Dependabot checks local without comments or provider keys.
- Keep `src/templates/ci-kit.yml` and `src/templates/ci-kit-ai.yml` byte-for-byte identical to the corresponding repository templates in `../internal/initcmd/templates/`, including the final newline. Preserve action commit pins and the binary version. To refresh the site copies from this directory, run `cp ../internal/initcmd/templates/ci-kit{,-ai}.yml src/templates/` in Bash.
- Edit customized workflows and sample rules in `src/workflows.ts`. Keep Storybook scripts separate from any privileged comparison. The ci-doctor setup lives in `src/doctor.ts` and Release previews use `src/release.ts`. Verify all five actions before updating `ACTION_REF` in `src/data.ts`.
- The pinned workflows and downloads use v0.6.1. The License workflow supports a custom reviewed action SHA with a matching source build.
- The License example uses fictional license terms and simulated Jev decisions in `src/components/LicenseDemo.tsx`. Keep the setup read-only and offline. The source action needs a reviewed SHA in `src/templates/license.yml` before use. Keep its sample aligned with [the action guide](../actions/license/README.md).
- The Test Check example in `src/components/TestCheckDemo.tsx` uses results recorded with Vitest on a two-commit sample. Keep `src/templates/test-check.yml` identical to the [action example](../actions/test-check/README.md#pull-requests). It pins the first release that includes the action.
- Keep the example checkout changes consistent across the walkthrough, tool demos and guides. The Prove demo shows [sample calls](../docs/prove.md#replay-a-checkout-change) without executing project code. The Prove setup downloads a separate `.github/workflows/prove.yml` for isolated runners. Keep `src/templates/prove.yml` identical to the [action example](../actions/prove/README.md#workflow). Update the source pin and `provePin` in `scripts/site.test.mjs` together. Leave discovery off by default. The lint and brief demos use client-side examples. The CI Doctor walkthrough uses fictional evidence, model responses and history in `src/components/doctor-cases.ts` and `src/components/DoctorMemory.tsx`. Keep it offline and free of real credentials. The visual demo uses screenshots and measurements captured by ci-kit.

The local Release example uses a v0.4.0 customer report in `src/release-sample.json` with the sample repository removed. Keep source references inside the review. The resolved customer notes should match a second run with the verified migration instruction.

### Regenerate checkout screenshots

The script compares the committed checkout PNGs in `public/checkout/` with the v0.4.0 CLI and saves the full diff, focus crop and `src/checkout.json`. No browser is needed. The matching lint and brief reports in `src/checkout-{lint,brief}.json` come from a committed checkout fixture without GitHub source links. Use `--offline --explain --json` for lint and `--json` for the brief.

```bash
CI_KIT_BIN=/path/to/ci-kit node scripts/fixtures.mjs
```

The script uses `ci-kit` on the shell path if `CI_KIT_BIN` is unset. Review the generated images and pixel counts together.

## Vercel

Set the root directory to `site`, the framework to Vite, the build command to `npm run build` and the output directory to `dist`. The build writes each article, its metadata and the sitemap. Keep the canonical URLs in `index.html`, `src/data.ts` and `public/robots.txt` aligned with the production host (`www.ci-kit.com`). The apex domain redirects there. Guide titles live in `src/docs.ts`, example titles in `src/examples.ts`, and the structured data and interactive example metadata in `src/metadata.ts`. The legacy `/docs/jev-lint` route serves the canonical Lint article and preserves section bookmarks. Keep direct requests to `/docs` and its child routes mapped to the generated HTML.

Kit’s six pixel-art poses are drawn in `scripts/kit-sprites.mjs`. Run `npm run sprites` after editing the tiles to rebuild `public/kit.png`. Each pose has an opening gesture and a looping idle animation.

## Privacy

`src/Privacy.tsx` holds the notice at `/privacy`. The site sets no cookies. It stores the animation choice for the current tab and remembers either analytics choice in local storage for 180 days. Bump the key version in `src/components/CookieSettings.tsx` if the purpose changes.

With Chrome installed, `npm test` exercises consent and withdrawal across tabs using a local stand-in for the remote script. Only production builds load Vercel Web Analytics, and only after **Allow**. Keep the script behind that check. Unmounting the React component leaves Vercel’s script running, so `beforeSend` also checks consent on every event. To verify on a deployment with Web Analytics enabled, open a clean browser profile and check the Network panel. Expect no analytics requests before consent or after **Decline**. Choose **Allow** under **Cookie settings** in the footer, check for a page view, then decline and navigate again. The site should remain usable throughout.

## Agent and social previews

The build writes `/llms.txt` and `/docs/agents.md` from the guides and the read-only prompts in `src/agents.ts`. Each homepage tool copies its own prompt from the same source. The hero starts with CI Doctor and advances every eight seconds. Choosing a tool, focusing a control, or scrolling into an example stops the rotation. Deep links and reduced motion skip it. Link to `/#start/agents` for a review prompt customized to the selected checks.

The Share button links to prerendered examples such as `/examples/ci-doctor/test`. These links preserve the selected tool and failure case. They omit local edits, credentials and setup choices. Edit the titles in `src/examples.ts`. Run `npm run cards` with Chrome installed to refresh the 1200 × 630 previews in `public/og.png` and `public/share/` after changing titles, fonts or artwork. The report card uses `reportCard` in `src/research/metadata.ts`. Keep counts out of the image so new snapshots only need to update the report description. Production builds use these checked-in files.

## Learn and visibility

The [Learn library](https://www.ci-kit.com/learn) and its articles use `src/learn/catalog.ts` for navigation, search, prerendering and the agent index. Essays also carry an author, a cover and a 1200 × 630 share image, and can be copied as Markdown. Verify commands in disposable checkouts and review linked provider prices and limits before updating the dated articles. Keep published study data under a versioned `public/reports/` path and link the reproduction script and any misses. Keep the public Google and Bing verification files at the site root.

The [monthly visibility tracker](../scripts/visibility/README.md) stores observations outside this repository. It requires no model keys or client-side analytics. Run its tests from the repository root with `node --test scripts/visibility/track.test.mjs`.
