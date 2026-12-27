---
type: spec
project_id: orch
phase: 22
version: 0.2
depends_on:
  - docs/prd/008-desktop-auto-update.md
  - docs/arch/008-desktop-auto-update.md
consumed_by:
  - orch-atomizer
generated_by: orch-spec
generated_at: 2026-12-26
title: Desktop update — releases and the check
---

# F22 — Desktop update: releases and the check

Milestone M1 of docs/prd/008-desktop-auto-update.md: every release carries an
installable app and a manifest, and the app's notice reads the manifest, once a
day, without `api.github.com`. The manifest is `desktop.json`, an asset of each
version's own release, read through `releases/latest/download/`. Read docs/arch/008-desktop-auto-update.md
(D1, D2, C1 to C4) first. Never open or replace an installed orch app.

## F22.1 — Package: release

### F22.1.T1 — Signed releases carry the app as a zip, and a manifest is written

In `.github/workflows/release-desktop.yml`, job `package`:

- For a signed build, make `orch-desktop_<tag>_macos_universal.zip` in `dist/`
  from the stapled `desktop/bin/orch.app` with
  `ditto -c -k --norsrc --keepParent`, and its `.sha256` in the same shape as
  the DMG's. Before the upload step, check the zip: exactly one top-level entry
  `orch.app`, no `__MACOSX/` or `._*` entries, and, unzipped into a temporary
  folder, `spctl --assess --type execute` and `xcrun stapler validate` pass.
- A dry run also builds a zip and runs the entry checks, skipping `codesign`,
  `spctl` and `stapler`. An unsigned build puts no zip and no `desktop.json` in
  `dist/`. The zip and its checks are `desktop/scripts/update-archive.sh`.
- Write `dist/desktop.json` with `desktop/scripts/update-manifest.sh <tag>
  <zip>`: the JSON of the arch's *Data model*. POSIX sh, no `jq`. Run it for a
  `vN.N.N` version only; a dry run passes `v0.0.0`, and a tag with a suffix
  writes no manifest.
- The `publish` job (`desktop/scripts/publish-release.sh`) uploads the zip and
  its `.sha256` next to the DMG when they exist.

Change the last `ditto` of `desktop/scripts/sign-macos.sh` to add `--norsrc`.
Document the new assets in `docs/RELEASING.md`, *Desktop app*.

Done when: these tests pass in `scripts/desktop_release_test.go` (they run the
scripts with `sh` and fake macOS tools; skip on windows) — the manifest has the
tag, the release page URL, the download URL under `releases/download/<tag>/`,
the file's size and sha256; a tag that is not `vN.N.N`, or no archive, exits
non-zero and prints nothing; a zip with anything but `orch.app`, or an
extracted app that fails a check, leaves no zip.

Verify: `go test -run DesktopRelease ./scripts/`. The workflow itself is checked
by the PR's dry run. When it passes, finish; add no more tests.

- **Model**: claude/sonnet
- **Estimate**: 3h
- **Reason**: Release workflow and signing script; a mistake ships to everyone.
- **Dependencies**:
- **Files**:
  - `.github/workflows/release-desktop.yml`
  - `desktop/scripts/sign-macos.sh`
  - `desktop/scripts/update-archive.sh`
  - `desktop/scripts/update-manifest.sh`
  - `scripts/desktop_release_test.go`
  - `docs/RELEASING.md`

### F22.1.T2 — Upload the manifest last, and fail loudly without it

In `release-desktop.yml`:

- Job `publish`, `desktop/scripts/publish-release.sh`: when `desktop.json` is in
  the artifact, upload it to the tag's own release after every other upload
  (DMG, zip, their `.sha256`), with `--clobber`, and only once the zip on the
  release, downloaded again, matches it. When the run has a zip, delete the
  release's old `desktop.json` before the first upload, so that a re-run shows
  apps a 404 meanwhile, not a manifest that disagrees with the new archives. No
  manifest for a fork, a suffixed tag, a GitHub pre-release, an unsigned build
  or a dry run.
- A last job `missing`, `needs: [package, publish]`, `permissions: {issues:
  write}`: it runs (`if: always() && ...`) when a release was to be published
  (a tag push that is not `-py`, or a dispatch with `publish` on) and `package`
  or `publish` did not succeed, cancellation and timeout included. It writes
  `::error::` and opens an issue *The macOS app of <tag> was not published*,
  with the run's URL and how to re-run; if an open issue has that title, it
  comments there instead.
- `docs/RELEASING.md`, *Desktop app*: apps read
  `releases/latest/download/desktop.json`; re-running the failed jobs repairs a
  release; to withdraw a bad release, delete it or mark another as latest
  (`gh release edit <tag> --latest`), which works only if that one carries
  `desktop.json`, and installed apps never downgrade; do not enable immutable
  releases (assets are added after publication).

Done when: these tests pass in `scripts/desktop_release_test.go` — with a fake
`gh`, the old manifest is deleted before the first upload and the new one is
uploaded last; a failed upload, other bytes on the release, a fork or a
pre-release publish none; the issue is opened, or commented on when open.

Verify: `go test -run DesktopRelease ./scripts/` and the PR's dry run. When they
pass, finish; add no more tests.

- **Model**: claude/sonnet
- **Estimate**: 2h
- **Reason**: Release automation with write access to releases.
- **Dependencies**: F22.1.T1
- **Files**:
  - `.github/workflows/release-desktop.yml`
  - `desktop/scripts/publish-release.sh`
  - `desktop/scripts/report-missing-app.sh`
  - `scripts/desktop_release_test.go`
  - `docs/RELEASING.md`

## F22.2 — Package: data

### F22.2.T1 — Read the update manifest

New `internal/update/manifest.go`, as the *Interfaces* and *Data model* of
docs/arch/008-desktop-auto-update.md state: `Manifest`, `Archive`,
`ManifestURL`, `ParseManifest` and `Client.Manifest(ctx, url)` (GET, 64 KiB
limit, redirects followed, 404 is its own sentinel error `ErrNoManifest`,
`Client.HTTP` as for the releases). `ManifestURL` is under `releases/latest/`;
the URLs inside a manifest never are. `ParseManifest` refuses: unknown `schema`; `version` that
`parseVersion` does not read, and a `url` that is not that version's release
page. An `archive` whose URL is not the version's universal zip, whose size is
zero or less or above 1 GiB, or whose sha256 is not 64 hex characters is
dropped: the version is announced and nothing is downloaded. These forms are a
frozen contract (`docs/RELEASING.md`).

Add only the new files; `desktop.go` stays until F22.3.T1.

Done when: these tests pass in `internal/update/manifest_test.go` — a signed
manifest parses; one without `archive` parses with a nil Archive; each refusal
above; a 404 gives `ErrNoManifest`; the real shape written by
`desktop/scripts/update-manifest.sh` (copied into the test as a literal) parses.

Verify: `go test ./internal/update/`. When it passes, finish; add no more tests.

- **Model**: claude/sonnet
- **Estimate**: 2h
- **Reason**: Small parser, but it is the input of an updater.
- **Dependencies**:
- **Files**:
  - `internal/update/manifest.go`
  - `internal/update/manifest_test.go`

## F22.3 — Package: check

### F22.3.T1 — The app's check reads the manifest, every day, from Go

Rewrite `desktop/updates.go` (today: `update.CheckDesktop` on the releases API,
error ignored, scheduled by the page):

- The checker reads `update.ManifestURL` through `Client.Manifest`, keeps the
  result and `checkedAt` / `checkError` in
  `os.UserConfigDir()/orch/updates/state.json` (use `userConfigDir` from
  `paths.go` and `writeFileAtomic`; the shape is the arch's *Data model*; keep
  unknown fields out, later tasks add them).
- A goroutine started from `main.go` wakes every 15 minutes and decides by wall
  clock; the first check is 30 s after start. It runs with the window closed.
  Use an injected clock and ticker. It stops with the app.
- A check that reads a manifest counts, whether it is newer than, equal to or
  older than the running version: the next is in 24 h. `ErrNoManifest` (a 404)
  is **quiet**: no error, not today's check, the next in 1 h, at most 4 requests
  in the 24 h that start with the first of them, then a new round. Keep the
  round (`start`, `tries`) in `state.json`, so that reopening the app does not
  reset it (a start inside a spent round asks nothing). Any other failure sets
  `checkError` and retries in 1 h.
- `ErrNoManifest` changes nothing kept and sets no `checkedAt`. A manifest that
  was read replaces the kept one, so a release withdrawn by the maintainer is no
  longer offered.
- A dev build and `ORCH_NO_UPDATE_CHECK` do nothing, not even create the
  folder. *Update check* off stops the schedule's requests; `CheckForUpdateNow`
  still asks.
- `CheckForUpdate` answers from what is kept, without a request. Keep the
  `DesktopUpdate` shape and add `checkedAt`, `checkFailed` and `pending` (the
  newest release answered 404: Settings says so, never *Up to date*); `latest` is set
  only when the manifest's version is newer than `version`.
- Delete `DesktopReleases`, `CheckDesktop`, `DesktopCachePath`,
  `IsDesktopAsset` and `DesktopAssetPrefix` with their tests from
  `internal/update/desktop.go` (nothing else uses them; check with `rg`), and
  adjust the comment at `update.go` that names them.
- Settings (`SettingsGeneral.tsx`, `UpdatesGroup`): show the last check's time
  and, when it failed, that it failed. Rewrite `settings.updates.check_hint`
  (en, es, pt): the app reads one file from github.com about once a day.
- `desktop/README.md`, *Network calls*: the manifest URL instead of the API,
  and how often (up to 4 requests a day while the newest release has no
  manifest).
- Regenerate the bindings (`wails3 generate bindings` with the flags of
  `.github/workflows/desktop.yml`).

Done when: these tests pass in `desktop/updates_test.go` — a newer manifest is
announced; with the clock advanced 25 h a second request is made without any
call from the page; an equal or older version shows no failure and counts as
today's check; a 404 shows no failure, is asked again after 1 h and not before,
and at most 4 times in 24 h, also across a restart of the checker; a 404 keeps the known release and an older manifest withdraws it;
after a transport failure the next is in 1 h; a failed check is reported and
keeps the last known release; a dev build, the variable and the switch make no
request; `CheckForUpdateNow` asks with the switch off.
And in `desktop/frontend/src/shell/Settings.general.test.tsx` — a failed check
is shown.

Verify: `cd desktop && CGO_ENABLED=0 go test -tags purego . && cd frontend && pnpm test -- Settings.general UpdateNotice`.
When it passes, finish; add no more tests.

- **Model**: claude/sonnet
- **Estimate**: 4h
- **Reason**: Crosses Go, bindings and window; scheduling needs care.
- **Dependencies**: F22.2.T1
- **Files**:
  - `desktop/updates.go`
  - `desktop/updates_test.go`
  - `desktop/main.go`
  - `internal/update/desktop.go`
  - `internal/update/desktop_test.go`
  - `internal/update/update.go`
  - `desktop/frontend/bindings/`
  - `desktop/frontend/src/shell/SettingsGeneral.tsx`
  - `desktop/frontend/src/shell/Settings.general.test.tsx`
  - `desktop/frontend/src/shell/UpdateNotice.test.tsx`
  - `desktop/frontend/src/i18n/parts/settings.ts`
  - `desktop/README.md`
