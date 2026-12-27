# ci-kit site

[ci-kit.com](https://ci-kit.com) is a static React site built with Vite, TypeScript and Tailwind. The homepage and nine guides are prerendered. Search, Ask Kit, examples and workflow downloads run in the browser.

## Develop and test

Run these commands from `site/`.

```bash
npm ci
npm run dev
```

`npm test` builds the site, checks the exported routes and fragments, and verifies the starter ZIP against the documentation. Use `npm run preview` to inspect the production output.

## Update the site

- Edit the guides in `src/docs.ts`. The article headings also feed the section navigation and local search.
- Edit the starter workflows and example lint rule in `src/workflows.ts`. The ci-doctor setup lives in `src/doctor.ts`. Release previews use `src/release.ts`. Before updating `ACTION_REF` in `src/data.ts`, verify the five action paths and inputs at the new version. The action ref selects the ci-kit implementation. The comparison base defaults to the PR target and can be overridden in Setup.
- Keep the example checkout changes consistent across the walkthrough, tool demos and guides. The lint and brief demos use client-side examples. The CI Doctor walkthrough uses fictional evidence, model responses and history in `src/components/doctor-cases.ts` and `src/components/DoctorMemory.tsx`. Keep it offline and free of real credentials. The visual demo uses screenshots and measurements captured by ci-kit.

The local Release example uses a v0.4.0 customer report in `src/release-sample.json` with the sample repository removed. Keep source references inside the review. The resolved customer notes should match a second run with the verified migration instruction.

### Regenerate checkout screenshots

The script compares the committed checkout PNGs in `public/checkout/` with the v0.4.0 CLI and saves the full diff, focus crop and `src/checkout.json`. No browser is needed. The matching lint and brief reports in `src/checkout-{lint,brief}.json` come from a committed checkout fixture without GitHub source links. Use `--offline --explain --json` for lint and `--json` for the brief.

```bash
CI_KIT_BIN=/path/to/ci-kit node scripts/fixtures.mjs
```

The script uses `ci-kit` on the shell path if `CI_KIT_BIN` is unset. Review the generated images and pixel counts together.

## Vercel

Set the root directory to `site`, the framework to Vite, the build command to `npm run build` and the output directory to `dist`. The build writes each article, its metadata and the sitemap. The legacy `/docs/jev-lint` route serves the canonical Lint article and preserves section bookmarks. Keep direct requests to `/docs` and its child routes mapped to the generated HTML.

Kit’s six pixel-art poses are drawn in `scripts/kit-sprites.mjs`. Run `npm run sprites` after editing the tiles to rebuild `public/kit.png`. Each pose has an opening gesture and a looping idle animation.
