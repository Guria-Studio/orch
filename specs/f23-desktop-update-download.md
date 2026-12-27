---
type: spec
project_id: orch
phase: 23
version: 0.1
depends_on:
  - docs/prd/008-desktop-auto-update.md
  - docs/arch/008-desktop-auto-update.md
  - specs/f22-desktop-update-releases.md
consumed_by:
  - orch-atomizer
generated_by: orch-spec
generated_at: 2026-12-26
title: Desktop update — download and keep a verified app
---

# F23 — Desktop update: download and keep a verified app

Milestone M2: a newer app is downloaded, verified and kept, with the rules for
when. Nothing here runs by itself in the app yet: F24.2.T1 wires it, so every
merge is releasable. Read docs/arch/008-desktop-auto-update.md (D2 to D5, D11)
first. Tests use temporary folders only; never `/Applications`, never the real
home.

## F23.1 — Package: skeleton

### F23.1.T1 — Stager: download with pkg/updater, keep it outside the app's folder

New `desktop/updatestage.go`, the `stager` of the arch's *Interfaces*:

- `orchProvider` implements `updater.Provider` from a `update.Manifest`: `Check`
  returns a release only for a manifest with an archive and a version newer
  than the current one; it sets `Artifact{Filename:"orch.zip", Size}` and
  `Verification{DigestAlgo:"sha256", Digest}` always (never nil). `Download`
  streams the URL (https, under
  `https://github.com/Guria-Studio/orch/releases/download/`, with redirects),
  refusing more bytes than `Size`, reporting progress.
- Use the real `updater.New(host)` with a `Host` that emits nothing (the app
  gives `app.Updater` later), `Window: updater.WindowNone`, no interval. Call
  `Check` then `DownloadAndInstall`; never `Restart`.
- Before downloading, list `wails-update-*` beside the app; on the first call of
  `Download`, record in `state.json` `staging` the one that was not there
  (another Wails app may use the same names: never delete one orch did not
  record).
- Move `DownloadedPath()` to `updates/<version>/orch.app` (rename; on a cross
  device error `ditto`, through an injected `commandRunner`), remove the staging
  folder, run the injected `verifier` on the moved app, and only then write
  `ready`. A failure removes what was fetched. Cancelling the context leaves
  nothing.
- `Ready()` reads `ready` and checks the app is there and newer than the
  current version (not verified: the caller does that). `Discard()` removes it.
- A function `cleanStale()`: removes the recorded `staging` folder, anything in
  `updates/` that is not the ready version, and a ready version not newer than
  the running one.

Declare here the whole `state.json` struct of the arch's *Data model*
(`updateState`, `builds` included) with one mutex-guarded load-and-save, moving
F22.3.T1's two fields into it: the checker, the stager and the policy all write
that file.

`updatetrust.go` is F23.2.T1: here declare only the `verifier`,
`commandRunner` and `verifyError` types and use a fake in the tests.

Done when: these tests pass in `desktop/updatestage_test.go`, with an httptest
server and a small zip holding `orch.app/` — a good archive ends ready with the
app under `updates/<version>/` and no `wails-update-*` left; a wrong digest or a
longer body keeps nothing and says `checksum`; a verifier failure keeps
nothing and names its check; cancel mid-download leaves nothing; a second newer
version replaces the first only after it verified (a failing second keeps the
first); `cleanStale` removes the recorded folder and leaves another
`wails-update-x` alone.

Verify: `cd desktop && CGO_ENABLED=0 go test -tags purego -run Stage .`. When it
passes, finish; add no more tests.

- **Model**: claude/opus
- **Estimate**: 4h
- **Reason**: The contract with pkg/updater and every file that may be deleted.
- **Dependencies**: F22.2.T1, F22.3.T1
- **Files**:
  - `desktop/updatestage.go`
  - `desktop/updatestage_test.go`
  - `desktop/updates.go`

## F23.2 — Package: trust

### F23.2.T1 — Verify the signature, the team and the version

New `desktop/updatetrust.go`: the `verifier` of D5 in
docs/arch/008-desktop-auto-update.md over the `commandRunner` of
`updatestage.go`. In order: the running bundle's `TeamIdentifier`
(`codesign -d --verbose=2`, stderr); `codesign --verify --deep --strict
-R=<requirement>` with the requirement of D5 (the identifier, the team and
Developer ID); `spctl --assess --type execute -vv`, notarized and not
overridden (D5); `CFBundleShortVersionString` of the candidate
(`plutil -extract ... raw`) equal to the manifest's version without the `v` and
greater than the running one (`update.Less`). Every command has a timeout; a
missing tool, a timeout or unreadable output is a failure, but only a definite
refusal bans the build (arch D5). The error carries
`team`, `signature`, `gatekeeper` or `version`. No Team ID on the running app is
`team`. Export the reader as `teamID(ctx, run, app)`: F24.2.T1 also uses it for
the eligibility code `unsigned`.

Done when: these tests pass in `desktop/updatetrust_test.go` with a fake runner
— the good case runs the four commands with exactly those arguments; a running
app with `TeamIdentifier=not set` fails; each command failing or timing out
fails with its name; a version equal to or older than the running one, or other
than the manifest's, is `version`.

Verify: `cd desktop && CGO_ENABLED=0 go test -tags purego -run Trust .`. When it
passes, finish; add no more tests.

- **Model**: claude/opus
- **Estimate**: 3h
- **Reason**: Security boundary of the whole feature.
- **Dependencies**: F23.1.T1
- **Files**:
  - `desktop/updatetrust.go`
  - `desktop/updatetrust_test.go`

## F23.3 — Package: eligibility

### F23.3.T1 — Whether this app can replace itself, and whether there is room

New `desktop/updatelocation.go` with a pure `eligibility(locationFacts) string`
returning the codes of C7 (docs/arch/008-desktop-auto-update.md), and the
functions that gather the facts: the bundle is the first `.app` part of
`os.Executable()` after `EvalSymlinks`; `dmg` is a path under `/Volumes/` on a
read-only volume; `translocated` contains `/AppTranslocation/`; `not-writable`
is a probe folder beside the bundle that cannot be made or removed; `volume`
is a probe of two empty folders beside it that cannot be exchanged with
`unix.RenamexNp(..., unix.RENAME_SWAP)`; `unsigned` is a fact the caller
gives (no Team ID, read by F23.2.T1's `teamID`; do not read it here).
`freeBytes(path)` with `unix.Statfs`, and `roomFor(size)`: at least
`max(800 MB, 4*size + 500 MB)` free on both the app's and the config folder's
volume. Darwin code in `updatelocation_darwin.go`; `updatelocation_other.go`
keeps Linux building. `golang.org/x/sys` becomes a direct requirement.

Done when: these tests pass in `desktop/updatelocation_test.go` — each code from
facts, in that order of precedence (`off-env` first); a writable temporary
folder passes the probes and leaves nothing behind; a read-only one is
`not-writable`; `roomFor` at the threshold and just below it.

Verify: `cd desktop && CGO_ENABLED=0 go test -tags purego -run 'Location|Room' . && CGO_ENABLED=0 GOOS=darwin go vet -tags purego .`.
When it passes, finish; add no more tests.

- **Model**: claude/sonnet
- **Estimate**: 3h
- **Reason**: Platform probes with a pure core.
- **Dependencies**: F23.1.T1
- **Files**:
  - `desktop/updatelocation.go`
  - `desktop/updatelocation_darwin.go`
  - `desktop/updatelocation_other.go`
  - `desktop/updatelocation_test.go`
  - `desktop/go.mod`

## F23.4 — Package: policy

### F23.4.T1 — When to download, and when not to try again

New `internal/appupdate/policy.go`: `Policy.Decide` of the arch's *Interfaces* and
the recording of outcomes in `state.json` `builds`, keyed by the archive's
sha256, per FR-12 of docs/prd/008-desktop-auto-update.md: off switches
(`ORCH_NO_UPDATE_CHECK`, *Update check*, a dev build) decide `none` and say to
discard what is kept; the automatic switch off decides `none` for an automatic
call but not for one the person asked for; the version already ready is never
downloaded again; a definite verification refusal is final for that sha and a
check that gave no answer waits for the next daily check, three times at most; three network
failures are final; a network failure waits for the next daily check; a
cancel stops automatic tries of that sha; no room is not an attempt (reason
`disk`); a newer version is downloaded while the old one stays.

Add `UpdateDownloadOff bool` (`json:"updateDownloadOff,omitempty"`) to `Prefs`
in `settings.go`, kept by `SetPrefs`.

The policy takes the eligibility and room answers as values: it does not import
F23.3's probes, so both tasks can run at once.

Done when: these tests pass in `internal/appupdate/policy_test.go`, one row per rule
above, with an injected clock; and in `desktop/settings_test.go` — a file
without the key downloads automatically, and `SetPrefs` keeps it.

Verify: `go test ./internal/appupdate/ -run Policy && cd desktop && CGO_ENABLED=0 go test -tags purego -run Prefs .`.
When it passes, finish; add no more tests.

- **Model**: claude/sonnet
- **Estimate**: 3h
- **Reason**: Rule table; well specified.
- **Dependencies**: F23.1.T1
- **Files**:
  - `internal/appupdate/policy.go`
  - `internal/appupdate/policy_test.go`
  - `desktop/settings.go`
  - `desktop/settings_test.go`
