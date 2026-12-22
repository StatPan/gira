# GitHub Pages Documentation Site

Gira's public documentation site is built from `docs-site/` with VitePress and deployed by `.github/workflows/pages.yml`.

The docs toolchain is separate from the product runtime. The product remains the Go-built `gira` binary; Node is used only to build static documentation.

## Build

```bash
npm ci
sh scripts/build-docs-site.sh docs-site site
```

The build emits static HTML into `site/` and verifies the required public pages exist.

For local editing:

```bash
npm run docs:dev
```

## Production Analytics

The production docs site loads Cloudflare Web Analytics at most once per
document on the exact origin `https://gira.statpan.com`. The Docs site workflow
passes the repository secret `GIRA_DOCS_CF_WEB_ANALYTICS_TOKEN` as the build
environment variable of the same name only to its main-push build step.

The VitePress configuration reads that variable at build time and injects a
guarded loader into the generated `head`. The loader refuses non-production
origins and duplicate insertion, and appends the Cloudflare beacon module with
its `data-cf-beacon` token configuration. When the variable is absent or empty,
the build emits no analytics markup. A configured value with unexpected
characters fails the build without printing the value.

Local builds, PR checks, release-validation docs builds, previews, and other
origins never load the beacon. Keep Cloudflare automatic Web Analytics
injection off for this host to avoid duplicate beacons. The docs contract runs
`node scripts/test-docs-analytics.mjs` and verifies the rendered `site` output
with `node scripts/check-docs-analytics.mjs site`; the Pages workflow runs the
same contract with the repository secret available to the main-push build.

## Deployment

Pull requests do not run this workflow. Docs changes are validated by the `Go
release` CI workflow's docs check (contract refresh/diff, docs-dependent Go
tests, link check, and site build) when `docs/` or `docs-site/` changes. Pushes
to `main` run this workflow to validate the docs contract, build `site/`, upload
the Pages artifact, and deploy it with GitHub Pages.

GitHub Pages is an enabled, required delivery path for pushes to `main`. Pages
configuration or deployment failures fail the corresponding workflow job. The
workflow emits an actionable error annotation before stopping; it does not
convert a failed Pages operation into a successful run. The Pages workflow is
deploy-only on pushes to `main` and never runs on pull requests.

## Custom Domain

The Pages artifact includes `CNAME` from `docs-site/public/CNAME` with:

```text
gira.statpan.com
```

DNS must be configured outside this repository. Point `gira.statpan.com` to GitHub Pages using GitHub's current custom domain guidance, then verify the domain in the repository Pages settings.
