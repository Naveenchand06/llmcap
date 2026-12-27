# Website

The page at <https://llmcap.naveenops.com>. Vue 3, Tailwind CSS and Vite, with the same layout as llmseal's site. The build prerenders the page, so it works without JavaScript.

```sh
npm install
npm run dev
npm run build    # writes dist/
npm run data     # recalculates src/machines.json, needs Go
```

## Deploy on Vercel

1. Import the repository and set **Root Directory** to `site`. `vercel.json` has the rest.
2. Under Settings, Domains, add `llmcap.naveenops.com`.
3. Point the `llmcap` DNS record at the target that Vercel shows.

## Editing

- Install commands, tables and links: `src/data.js`.
- Everything else on the page: `src/App.vue`.
- The demo and the example report come from llmcap's own code. The machines are listed in `gen/main.go`. Run `npm run data` when the estimator or the report changes, and raise `release` there with each release.
- `vercel.json` sets a strict Content-Security-Policy. Inline scripts, `style` attributes and external files are blocked. The one exception is the YouTube player frame, which `src/components/Video.vue` loads on click.
