# ci-kit site

Static marketing and demo site for [ci-kit](https://github.com/liorheber/ci-kit). Vite, React, TypeScript, and Tailwind. No server and no database.

Production: [https://ci-kit.com](https://ci-kit.com)

## Develop

```bash
cd site
npm install
npm run dev
```

## Build

```bash
cd site
npm run build
```

## Vercel

Create a Vercel project from `liorheber/ci-kit` with:

- Root Directory: `site`
- Framework: Vite
- Build Command: `npm run build`
- Output Directory: `dist`

The Go module at the repository root is unused by this site.
