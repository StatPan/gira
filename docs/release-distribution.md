# Release And Distribution

Gira ships as one Go-built binary. Package-manager channels are wrappers around that binary, not alternate runtimes.

## Version Policy

- Stable releases are created from `v*` tags only.
- Publishing workflows accept only `vMAJOR.MINOR.PATCH` release tags. Treat tag
  names, refs, and PR content as untrusted input until the workflow has
  validated the tag shape.
- Published release assets are immutable. Reusing a tag or replacing assets for the same version is a release defect; publish a new patch version instead.
- Pull requests run affected validation checks; `main` pushes, the weekly schedule, and PRs labeled `ci:full` run the full validation suite. A no-input workflow dispatch runs a read-only CI pass, candidate dispatch validates without publishing, and `npm_tag` dispatch backfills npm without the build matrix. None of these automatically create a stable release.
- Version bump rule (applies from v1 onward; agents decide without asking):
  - patch: fixes, docs and internal refactors only. No new command, flag,
    config key or JSON field.
  - minor: any additive user-facing surface (new command, flag, config key,
    JSON field or opt-in behavior), even when shipped together with fixes.
  - major: only a break of the stable surface: removing or renaming a
    command, flag or config key; changing a default; breaking a JSON output
    that carries no `schema_version` (removing or renaming a field, changing
    its type or nullability); or breaking a self-versioned report without
    bumping its `schema_version` (see below).
  - A JSON report that carries its own `schema_version` (goal, PM and
    dispatch reports) is self-versioned: consumers detect the change from
    that field. Bumping it (for example `goal-plan/v1` to `goal-plan/v2`) is
    a minor release with a "Changed output formats" list in the changelog
    that names each schema and the migration. It is not a major release.
    Any breaking change to such a report (removing or renaming a field,
    changing its type, nullability or meaning) must bump its
    `schema_version` in the same change. A break left under the old
    `schema_version` ranks as major for the release that would ship it, so
    add the bump before tagging. If such a break is found only after it
    shipped, published tags stay as they are: record it under "Breaking
    changes" in a changelog note and bump the schema in the next release,
    which follows the normal rule.
  - The highest-ranked change since the last tag decides the bump. A release
    with few user-visible changes does not become major because of an
    internal change or a self-versioned report change that bumps its
    `schema_version`. An unbumped break of a self-versioned report is still
    major, as above.
- Release cadence: batch changes instead of releasing after every merge.
  After each merge, and when an agent starts work in this repository, the
  agent checks the `Unreleased` section of
  `CHANGELOG.md` and starts release validation, without asking, when any of
  these holds. Cadence does not grant permission to skip readiness checks:
  - it contains a security fix, or a fix for a bug that blocks a documented
    command or workflow (release right away);
  - it has three or more user-facing entries;
  - its oldest user-facing entry has been unreleased for 14 days or more.
  Otherwise the changes wait for the next check.
  A major release must open its changelog entry with a "Breaking changes"
  list that names each change and the migration. A failing check, a blocked
  review or a failing release workflow stops the agent, which reports
  instead of tagging.
- v4.0.0 was cut as a major for self-versioned schema bumps, which this rule
  ranks as minor; it remains a major under this rule because it also changed
  check-count meaning under `finish-readiness/v1` and `finish-receipt/v1`
  (see the version note in its `CHANGELOG.md` entry).
- Every release should update `CHANGELOG.md` before the tag is pushed.

## Release Impact In Ticket Delivery

Release impact is decided with the ticket, not retrofitted during a tag. New
`story` tickets default to `user-facing`; Gira records that declaration in the
ticket and copies it to the linked PR. CI then requires that PR to update the
`Unreleased` section of `CHANGELOG.md`.

Use an explicit impact for work that is not a user-facing story:

```bash
gira ticket new "Internal cleanup" --type task --release-impact internal --dry-run
gira ticket new "No public note" --release-impact exempt --release-impact-reason "Docs-only typo" --dry-run
```

`exempt` always needs a reason. Existing PRs without a declaration remain
compatible; a legacy story is reported as `missing_release_impact` in ticket
status, while new Gira-managed stories receive the declaration automatically.

## Release Flow

1. Merge the candidate changes and release notes into `main`. Verify the release
   readiness checks on the final commit, including the release-notes change.
2. Record the full SHA and intended version, then dispatch a non-publishing run:

   ```bash
   gh workflow run release.yml --ref main -f candidate_version="$version" -f candidate_sha="$sha"
   ```

   This builds the five platform archives and docs snapshot, verifies the
   bundle, and installs and runs native Linux amd64 through the direct installer,
   npm, and PyPI wrappers. The install check verifies both the version and
   commit; it does not exercise the live registries. The other targets are
   cross-built, not natively executed. A candidate dispatch cannot publish.
3. Wait for success and attach the Actions run and representative workflow
   evidence to the release tracking issue. Exercise the changed workflows using
   the candidate binary in an isolated fixture or approved dogfood repository;
   include meaningful success and failure cases. Missing or failed evidence
   blocks tagging. If the commit or intended version changes, start over with
   a matching candidate; do not tag a newer commit on old evidence.
4. Tag the validated SHA (not the moving branch tip), for example
   `git tag -a "$version" "$sha" -m "gira $version"` and then push the tag.
   The tag run repeats the automated checks on its own build and requires a
   successful, non-expired candidate bundle from `main` for the exact SHA and
   version before publishing any new release or channel.
5. After publication, smoke-test the live installer and configured channels
   before announcing the release. This checks registry and delivery behavior;
   it does not replace the pre-tag gate.
6. Optionally capture an adoption signal snapshot for the release using
   `docs/adoption-signal-model.md`. The snapshot is directional evidence only;
   do not convert package downloads into active-user claims.

The README on `main` should describe the next public release surface only after that release is tagged. If `main` documents commands that are not in the latest stable tag, cut a new minor or patch release before directing users to the installer.

## Channels

### install.sh

`install.sh` is the direct install path. It downloads the tagged GitHub Release archive for the current platform, verifies `checksums.txt`, and installs the binary.

### npm and bun

`@statpan/gira` is an npm-compatible wrapper. It resolves the package version to the matching GitHub tag, downloads the release archive, verifies checksums, and installs the native binary under the package `vendor/` directory. Bun uses the same npm registry package.

Publishing uses npm trusted publishing (GitHub Actions OIDC), so there is no `NPM_TOKEN` to rotate. The `npm` job in `.github/workflows/release.yml` runs after the GitHub Release succeeds, with `id-token: write`; a tag push publishes with provenance. Only one npm publish runs at a time, and the job refuses to publish if it cannot read the current npm `latest`.

One-time setup on npmjs.com, by the package owner: `@statpan/gira` → Settings → Trusted Publisher → GitHub Actions, organization or user `StatPan`, repository `gira`, workflow filename `release.yml`, no environment. After that, the `NPM_TOKEN` repository secret is unused and can be deleted.

To backfill npm for an existing release whose npm publish failed, run the workflow manually with that tag:

```bash
gh workflow run release.yml --ref main -f npm_tag=vX.Y.Z
```

A manual run publishes only to npm. It refuses a tag whose GitHub Release is a draft or lacks any platform archive or `checksums.txt`, and npm refuses a version that is already published. Either path moves the `latest` dist-tag only when the version is newer than the current npm `latest`; an older version gets the `backfill` dist-tag. A tag push publishes with provenance; a manual backfill runs on `main` while building the tag, so it publishes without provenance rather than attest the wrong commit.

### PyPI

`gira-cli` is a Python packaging wrapper for uv, pip, and pipx installs. It resolves the package version to the matching GitHub tag, downloads the release archive on first command execution, verifies `checksums.txt`, and caches the native binary under `~/.cache/gira-cli` by default.

The native binary cache root is `GIRA_PYPI_CACHE_DIR` when set, otherwise `~/.cache/gira-cli`. Each release is cached under `<root>/<version>`. Stale wrapper-managed release caches can be previewed and removed with:

```bash
gira cache prune --dry-run
gira cache prune --apply
```

The prune command only removes direct child stable semver release directories older than the active Gira version. It skips the active version, newer versions, malformed entries, files, symlinks, and any directory containing the current executable. Use `--root PATH` for a custom cache root and `--json` in automation.

Agents that need release awareness should call `gira update --notify-once --json`.
When a newer stable release exists, the JSON report includes a `notice` object
with `kind: new_version`, the latest version, and a channel-specific `next_step`.
The once marker is local state only; Gira still does not run package managers or
mutate repositories from the upgrade path.

Normal `gira` commands also run a passive, rate-limited release check and emit a
one-time stderr notice for a new latest release. This gives AI agents an update
signal during ordinary CLI usage without corrupting JSON stdout. Set
`GIRA_UPDATE_NOTICE=off` or `GIRA_DISABLE_UPDATE_NOTICE=1` to opt out.

Publishing requires `PYPI_API_TOKEN`. If the secret is missing, the release workflow skips PyPI publishing without blocking the GitHub Release.

### Homebrew

Homebrew publishing targets `StatPan/homebrew-tap`. The release workflow updates `Formula/gira.rb` with the tagged archive URLs and checksums.

Publishing requires `HOMEBREW_TAP_TOKEN`. If the secret is missing, the release workflow skips the tap update without blocking the GitHub Release.

## Workflow Trust Boundary

Pull requests run affected build and documentation validation without
package-manager publish authority; `main` pushes, the weekly schedule, and PRs
labeled `ci:full` run the full validation suite. GitHub Pages deploy permissions
are granted only to the deploy job on `push`, not to the CI docs check on pull
requests. Package publish tokens are scoped to the token check and publish steps
instead of the entire job.

Before publishing, the release workflow validates the tag name and passes release
metadata to scripts as data through environment variables. Do not interpolate
unchecked refs into generated package metadata or release scripts.

## Required Release Checks

- `gira version` reports the tagged version.
- `gira version --json` includes `version`, `commit`, and `date`.
- `install.sh` succeeds against the release archive and checksum asset.
- npm wrapper tests pass.
- PyPI wrapper tests pass.
- GitHub Release assets include Linux, macOS, Windows archives and `checksums.txt`.

## Adoption Snapshot

After publishing or before a public announcement, maintainers may capture a
small adoption signal snapshot:

```bash
curl -fsSL 'https://api.npmjs.org/downloads/point/last-week/@statpan/gira'
curl -fsSL 'https://pypistats.org/api/packages/gira-cli/recent'
gh api repos/StatPan/gira/releases --paginate
gh api repos/StatPan/gira/traffic/views
gh api repos/StatPan/gira/traffic/clones
gh api repos/StatPan/gira
```

Use the snapshot to compare release channels and docs interest. It is not a
product analytics system and must not include user-identifying telemetry.
