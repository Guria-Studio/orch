---
type: spec
project_id: orch
phase: 22
version: 0.1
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
day, without `api.github.com`. Read docs/arch/008-desktop-auto-update.md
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
- A dry run also builds a zip and runs the entry checks, skipping `spctl` and
  `stapler`. An unsigned build puts no zip in `dist/`.
- Write `dist/desktop.json` with `desktop/scripts/update-manifest.sh <tag>
  [<zip>]`: the JSON of the arch's *Data model*. With no zip argument (unsigned)
  it has no `archive`. POSIX sh, no `jq`. Run it for a `vN.N.N` version only; a
  dry run passes `v0.0.0`, and a tag with a suffix writes no manifest.
- The `publish` job uploads the zip and its `.sha256` next to the DMG when they
  exist.

Change the last `ditto` of `desktop/scripts/sign-macos.sh` to add `--norsrc`.
Document the new assets in `docs/RELEASING.md`, *Desktop app*.

Done when: these tests pass in `desktop/updatemanifest_script_test.go` (they run
the script with `sh` on a temporary file; skip on windows) — with a zip the
JSON has the tag, the release page URL, the download URL under
`releases/download/<tag>/`, the file's size and sha256; without one there is no
`archive` key; a tag that is not `vN.N.N` exits non-zero and prints nothing.

Verify: `cd desktop && CGO_ENABLED=0 go test -tags purego -run UpdateManifestScript .`.
The workflow itself is checked by the PR's dry run. When it passes, finish; add
no more tests.

- **Model**: claude/sonnet
- **Estimate**: 3h
- **Reason**: Release workflow and signing script; a mistake ships to everyone.
- **Dependencies**:
- **Files**:
  - `.github/workflows/release-desktop.yml`
  - `desktop/scripts/sign-macos.sh`
  - `desktop/scripts/update-manifest.sh`
  - `desktop/updatemanifest_script_test.go`
  - `docs/RELEASING.md`

### F22.1.T2 — Publish the manifest on the desktop-update release

Add a job `manifest` to `release-desktop.yml`, after `publish`, on
`ubuntu-latest` (check out the repository and download the package artifact;
skip when there is no `desktop.json`), `permissions: contents: write`, with its own
`concurrency: {group: desktop-manifest, cancel-in-progress: false}` (never the
publish job's: a queued run must not cancel an upload). It:

1. Creates the release `desktop-update` if `gh release view desktop-update`
   fails: `--prerelease --latest=false --target main`, a title and notes saying
   it holds the app's update manifest and is not a version.
2. Downloads the current `desktop.json` if there is one, and stops without error
   when its version is newer than this run's (`sort -V`); an equal version is
   replaced (a re-signed build).
3. `gh release upload desktop-update dist/desktop.json --clobber`.

Put the "newer than" rule in `desktop/scripts/update-manifest.sh --newer <a> <b>`
(exit 0 when a is older than b) so it can be tested. In `docs/RELEASING.md`
say what `desktop-update` is, that it must stay a pre-release and not
*latest*, that the repository must not enable immutable releases, how to re-run
the job, and how to stop offering a bad release (upload the previous manifest
by hand; installed apps never downgrade).

Done when: these tests pass in `desktop/updatemanifest_script_test.go` —
`--newer` orders v0.9.0 before v0.10.0; equal versions are not newer; a bad
argument exits 2.

Verify: `cd desktop && CGO_ENABLED=0 go test -tags purego -run UpdateManifestScript .`.
When it passes, finish; add no more tests.

- **Model**: claude/sonnet
- **Estimate**: 2h
- **Reason**: Release automation with write access to releases.
- **Dependencies**: F22.1.T1
- **Files**:
  - `.github/workflows/release-desktop.yml`
  - `desktop/scripts/update-manifest.sh`
  - `desktop/updatemanifest_script_test.go`
  - `docs/RELEASING.md`

## F22.2 — Package: data

### F22.2.T1 — Read the update manifest

New `internal/update/manifest.go`, as the *Interfaces* and *Data model* of
docs/arch/008-desktop-auto-update.md state: `Manifest`, `Archive`,
`ManifestURL`, `ParseManifest` and `Client.Manifest(ctx, url)` (GET, 64 KiB
limit, 404 is its own sentinel error `ErrNoManifest`, `Client.HTTP` as for the
releases). `ParseManifest` refuses: unknown `schema`; `version` that
`parseVersion` does not read; a `url` or `archive.url` not starting with
`https://github.com/Guria-Studio/orch/releases/`; `archive.url` not under
`download/<version>/`; a size of zero or less or above 1 GiB; a sha256 that is
not 64 hex characters.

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
- A goroutine started from `main.go` wakes every 15 minutes and checks when 24 h
  of wall clock passed since the last success, or 1 h since the last failure;
  the first check is 30 s after start. It runs with the window closed. Use an
  injected clock and ticker. It stops with the app.
- `ErrNoManifest` is not an error to show: it means nothing to announce.
- A dev build and `ORCH_NO_UPDATE_CHECK` do nothing, not even create the
  folder. *Update check* off stops the schedule's requests; `CheckForUpdateNow`
  still asks.
- `CheckForUpdate` answers from what is kept, without a request. Keep the
  `DesktopUpdate` shape and add `checkedAt` and `checkFailed`; `latest` is set
  only when the manifest's version is newer than `version`.
- Delete `DesktopReleases`, `CheckDesktop`, `DesktopCachePath`,
  `IsDesktopAsset` and `DesktopAssetPrefix` with their tests from
  `internal/update/desktop.go` (nothing else uses them; check with `rg`), and
  adjust the comment at `update.go` that names them.
- Settings (`SettingsGeneral.tsx`, `UpdatesGroup`): show the last check's time
  and, when it failed, that it failed. Rewrite `settings.updates.check_hint`
  (en, es, pt): the app reads one file from github.com once a day.
- `desktop/README.md`, *Network calls*: the manifest URL instead of the API.
- Regenerate the bindings (`wails3 generate bindings` with the flags of
  `.github/workflows/desktop.yml`).

Done when: these tests pass in `desktop/updates_test.go` — a newer manifest is
announced; with the clock advanced 25 h a second request is made without any
call from the page; after a failure the next is in 1 h, not before; a failed
check is reported and keeps the last known release; a dev build, the variable
and the switch make no request; `CheckForUpdateNow` asks with the switch off.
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
