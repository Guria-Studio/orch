---
type: spec
project_id: orch
phase: 24
version: 0.2
depends_on:
  - docs/prd/008-desktop-auto-update.md
  - docs/arch/008-desktop-auto-update.md
  - specs/f22-desktop-update-releases.md
  - specs/f23-desktop-update-download.md
consumed_by:
  - orch-atomizer
generated_by: orch-spec
generated_at: 2026-12-26
title: Desktop update — install at quit and Restart now
---

# F24 — Desktop update: install at quit and Restart now

Milestone M3. Read docs/arch/008-desktop-auto-update.md (the table *What closes
on an update*, D6 to D10, D12) first. Tests use throwaway bundles in temporary
folders: never `/Applications`, never an installed orch, never the real home.

**Order rule: no release between F24.2 and F24.3.** F24.2 turns the download and
the install at quit on; F24.3 is what tells the person. Do not tag while the
first is on `develop` without the second.

**Amended after the review of F24.2** (owner's decisions, over the text below):

- *Download updates automatically* off means nothing is downloaded **and**
  nothing installs by itself, also a version already ready. That one stays in
  Settings with *Install when I quit* (`InstallAtQuit`); *Restart now* and
  *Install and restart* are choices of their own.
- Every quit question raised while quitting would install names the update and
  offers the three choices; server sessions alone still are what raises one. A
  question that did not name it, or that the page never showed, installs
  nothing.
- A check, a copy or a self-check that is killed or out of time is no answer:
  counted once a day, three days at most, never a ban; asking for the download
  starts the count again.

## F24.1 — Package: swap

### F24.1.T1 — The swap helper and the running lock

New `desktop/updateswap.go` (logic), `updateswap_darwin.go` (`flock`,
`renamex_np`, clone) and `updateswap_other.go`, as D6 to D8 of the arch.

- `runUpdateHelperIfRequested()`, the **first** line of `main()`: with
  `ORCH_DESKTOP_SWAP=1` it does the swap, logs to `updates/swap.log` and exits.
  It reads no settings and builds no service. It gets only the parent PID and
  the relaunch flag from the environment; the target is its own executable's
  bundle and the new app is `state.json`'s `ready`.
- Order: wait for the parent to end (5 min, else change nothing); put a copy
  beside the target at `.orch-update-<version>.app` (`unix.Clonefile`, else
  `ditto` through the `commandRunner`); verify **that copy** with the
  `verifier`; take `updates/running.lock` exclusive without blocking (held by
  an app: remove the copy, change nothing); exchange with
  `unix.RenamexNp(copy, target, unix.RENAME_SWAP)`; release; remove the old
  app now at the copy's path, then `updates/<version>` and `ready`; relaunch
  with `open` when asked, its variables cleared.
- A failure before the exchange keeps `ready`, counts `installFailures` and, at
  2, discards it (reason `install`). A held lock or a slow parent counts
  nothing.
- `holdUpdateLock(current)`, in `main()` right after the askpass hook, for
  release builds only: takes the lock shared (blocking) for the process's life,
  then, when the bundle's `CFBundleShortVersionString` differs from `current`,
  opens the bundle again and exits. It also removes `.orch-update-*.app` beside
  the bundle and calls the stager's `cleanStale`.
- `spawnUpdateHelper(relaunch bool)`: the running executable, detached
  (`Setsid`), stdio closed. Not yet called from anywhere but tests.

Steps between the copy and the clean-up go through an interface so Linux tests
drive them, and a test hook (a variable, no environment) can stop the helper
after any step.

Done when: these tests pass in `desktop/updateswap_test.go` — success replaces
the target and removes the leftovers; a failed verification, a parent that
stays, a held lock and a failed copy each leave the target byte for byte and
`ready` as said; stopping after each step leaves a complete app at the target;
two install failures discard; the helper run with a temporary home creates and
reads no `desktop.json`; a bundle whose version differs at start is reopened.

Verify: `cd desktop && CGO_ENABLED=0 go test -tags purego -run 'Swap|Helper|Lock' . && CGO_ENABLED=0 GOOS=darwin go vet -tags purego .`.
When it passes, finish; add no more tests.

- **Model**: claude/opus
- **Estimate**: 4h
- **Reason**: Replaces the installed app; atomicity and races decide safety.
- **Dependencies**: F23.1.T1, F23.2.T1, F23.3.T1
- **Files**:
  - `desktop/updateswap.go`
  - `desktop/updateswap_darwin.go`
  - `desktop/updateswap_other.go`
  - `desktop/updateswap_test.go`
  - `desktop/main.go`

### F24.1.T2 — A real swap on macOS CI

New `desktop/updateswap_e2e_darwin_test.go`, build tag `updatee2e`, run by a
job of its own, `desktop-update-swap`, in `.github/workflows/desktop.yml`
(`cd desktop && go test -tags updatee2e -run UpdateE2E .`), when the update's
files change and by hand. It builds two tiny
bundles in `t.TempDir()` (a small Go program as executable, an `Info.plist`
with `us.tryorch.desktop` and versions 0.0.1 and 0.0.2), ad-hoc signs them
with `codesign -s -`. The helper takes its target from its own executable, so
the 0.0.1 bundle's executable is a copy of the test binary, whose `TestMain`
runs `runUpdateHelperIfRequested` with a test verifier that keeps only
`codesign --verify` and the version check. It runs as a real child process with
a temporary home.

The production requirement is also checked here: `csreq -r- -t` accepts it, and
the production `verifier` refuses an ad-hoc bundle.

Done when: these tests pass in that file — success; relaunch (the fixture writes
a marker); parent still alive; lock held; a file of the staged app changed
after signing; a read-only folder; the target on another volume, an APFS and an
HFS+ disk image made with `hdiutil` (HFS+ may be refused as `volume`: assert
that either it swaps or it is not eligible, never half); `SIGKILL` of the
helper at each step, after which `codesign --verify` passes on the target.

Verify: `cd desktop && CGO_ENABLED=0 GOOS=darwin go vet -tags 'purego updatee2e' .`;
on a Mac with the space, `go test -tags updatee2e -run UpdateE2E .`, else the
pull request's `desktop-macos` job. When it passes, finish; add no more tests.

- **Model**: claude/sonnet
- **Estimate**: 4h
- **Reason**: Test and CI work on an existing design.
- **Dependencies**: F24.1.T1
- **Files**:
  - `desktop/updateswap_e2e_darwin_test.go`
  - `.github/workflows/desktop.yml`

## F24.2 — Package: service

### F24.2.T1 — Wire it: automatic download, Restart now, install at quit

**No release may be cut from the merge of this task until F24.3.T1 is merged.**

Turn the pieces on. `desktop/updates.go` gets the bound `Updates` service of the
arch's *Interfaces* (`Status`, `CheckNow`, `Download`, `Cancel`, `Impact`,
`RestartNow`, event `update`), replacing `Projects.CheckForUpdate` and
`CheckForUpdateNow`:

- After each check, the policy decides; `download` runs the stager in the
  background with `app.Updater`. At start, a kept `ready` app is verified again
  before it is reported as ready. Turning a switch off cancels; *Update check*
  off and the variable discard what is kept. `ServiceShutdown` cancels and
  waits, so pkg/updater removes its folder.
- After a check that read a manifest, a ready or downloading version greater
  than the manifest's is cancelled and discarded (`stager.Discard`): the
  maintainer withdrew it. A 404 discards nothing.
- Eligibility (F23.3.T1, with `teamID` for `unsigned`) and room are asked
  before each download and reported in `Status`.
- `app.OnShutdown`: with a ready app, updates on, and not "without installing",
  `spawnUpdateHelper(relaunch)`.
- `RestartNow`: only when ready; `quitting.approve()`, mark relaunch,
  `app.Quit()`.
- One fact decides what is said about servers, for quit and for *Restart now*:
  the app knows of a live session when it holds a remembered server tab
  (`Projects.remoteTabs`; a tab is forgotten when its session is closed or seen
  to end). No request to a server is made.
- `Impact()`: local terminals (`Terminals`), local conversations and how many
  are in a turn (`ChatService`), public links (`Tunnels.List`), unsaved files
  (`Drafts.unsaved`), and per server its remembered tabs, counted.
- `quit.go`: with a ready app, `shouldQuit` asks about the update **only** when
  there is a remembered server tab, even with nothing else pending; then
  `QuitAsk` gets `update` (version and servers with counts) and `Quit.Answer` a
  third argument, without installing. In every other case the update is
  installed with no question about it (questions quit already asks stay as they
  are, without the third answer). It uses only memory: it runs on the main
  thread. This is a default taken for the owner, open to their veto.
- Regenerate the bindings.

Keep the window compiling with the smallest change: `UpdateNotice` and
`SettingsGeneral` call the new service; F24.3.T1 builds the rest.

Done when: these tests pass in `desktop/updates_test.go` — a newer manifest is
downloaded with no call from the page, and not with the switch off; a kept app
failing verification at start is not ready; quitting with a ready app spawns the
helper once, without relaunch, and not after "without installing" nor with
*Update check* off; `RestartNow` spawns with relaunch and does not ask; `Impact`
counts each group; a manifest older than the ready version discards it and a 404
does not. In `desktop/quit_test.go` — ready plus a remembered server
tab asks; ready without one does not; a server tab without an update does not.

Verify: `cd desktop && CGO_ENABLED=0 go test -tags purego . && cd frontend && pnpm typecheck && pnpm test`.
When it passes, finish; add no more tests.

- **Model**: claude/opus
- **Estimate**: 4h
- **Reason**: Joins every part through the shutdown path.
- **Dependencies**: F23.3.T1, F23.4.T1, F24.1.T1
- **Files**:
  - `desktop/updates.go`
  - `desktop/updates_test.go`
  - `desktop/main.go`
  - `desktop/quit.go`
  - `desktop/quit_test.go`
  - `desktop/terminal.go`
  - `desktop/chat.go`
  - `desktop/frontend/bindings/`
  - `desktop/frontend/src/shell/UpdateNotice.tsx`
  - `desktop/frontend/src/shell/SettingsGeneral.tsx`
  - `desktop/frontend/src/shell/UpdateNotice.test.tsx`
  - `desktop/frontend/src/shell/Settings.general.test.tsx`

## F24.3 — Package: window

### F24.3.T1 — Ready, Restart now, the two dialogs and Settings

- `updates.ts`: one store (`useSyncExternalStore`) subscribed once to the
  `update` event; the status bar item is mounted twice
  (`statusbar/FitRow.tsx` measures it), so it holds no state or dialog.
- Status bar: *vX is ready · Restart now* **outside** `FitRow`, so it never
  folds into *More*, without a dismiss button. Its title says it installs on
  quit. Automatic failures show only the existing *is available* link.
- `shell/RestartConfirm.tsx` (`role="alertdialog"`, as `UpgradeConfirm.tsx`):
  the three groups of FR-6 of docs/prd/008-desktop-auto-update.md from
  `Impact()`, **Restart now** and **Later** (installed when you quit).
- `QuitDialog.tsx` and `quit.ts`: the update section and the third button
  *Quit without installing*.
- Settings: switch *Download updates automatically* (`updateDownloadOff`);
  with it off, **Install and restart** with progress and **Cancel**, opening
  the dialog when ready; the reason when unavailable; the last error.
- Strings in en, es and pt. Update the *check* hint: it now downloads.

Done when: these tests pass in `desktop/frontend/src/shell/UpdateNotice.test.tsx`
(ready shows the button and no ×; two mounted items subscribe once),
`RestartConfirm.test.tsx` (each group lists its counts; a server group says they
end at the next connection; Later calls nothing), `QuitDialog.test.tsx` (the
third button answers without installing) and `Settings.general.test.tsx` (the
switch saves; progress and cancel; an unavailable reason).

Verify: `cd desktop/frontend && pnpm typecheck && pnpm test`. When it passes,
finish; add no more tests.

- **Model**: claude/sonnet
- **Estimate**: 4h
- **Reason**: Window work on a fixed contract.
- **Dependencies**: F24.2.T1
- **Files**:
  - `desktop/frontend/src/updates.ts`
  - `desktop/frontend/src/shell/UpdateNotice.tsx`
  - `desktop/frontend/src/shell/UpdateNotice.test.tsx`
  - `desktop/frontend/src/shell/StatusBar.tsx`
  - `desktop/frontend/src/shell/RestartConfirm.tsx`
  - `desktop/frontend/src/shell/RestartConfirm.test.tsx`
  - `desktop/frontend/src/shell/QuitDialog.tsx`
  - `desktop/frontend/src/shell/QuitDialog.test.tsx`
  - `desktop/frontend/src/quit.ts`
  - `desktop/frontend/src/shell/SettingsGeneral.tsx`
  - `desktop/frontend/src/shell/Settings.general.test.tsx`
  - `desktop/frontend/src/i18n/parts/shell.ts`
  - `desktop/frontend/src/i18n/parts/settings.ts`

## F24.4 — Package: rehearsal

### F24.4.T1 — Try a real signed update before releasing it, and document updating

- A `workflow_dispatch` input `rehearsal` (boolean) in
  `.github/workflows/release-desktop.yml`: builds, signs and notarizes the app
  twice from the ref, stamped `v0.0.1` and `v0.0.2`, and uploads as one artifact
  the first's DMG, the second's zip and a `desktop.json`. It never uploads to a
  release and never runs the `publish` or `missing` jobs. It needs the signing
  secrets; without them it fails.
- `desktop/updates.go`: a release build with `ORCH_DESKTOP_UPDATE_DIR` set reads
  `desktop.json` and the archive from that folder (the archive's file name is
  the URL's last part) instead of the network. The manifest is parsed the same
  way and the verifier is unchanged, so only a newer app of the same team can be
  installed.
- `docs/RELEASING.md`: how to run the rehearsal **in a second macOS user account
  or a VM** (the build has the real app's bundle id, settings and servers),
  with `launchctl setenv`, what to check (ready, quit, reopen, Restart now,
  `swap.log`) and how to clean up.
- `desktop/README.md`: a section *Updating the app* (automatic download, the
  switches, where it waits, what closes, how to remove `updates/`) and rewrite
  *Network calls*: it downloads the archive, and installs only when the app
  quits or on Restart now.

Done when: these tests pass in `desktop/updates_test.go` — with the variable the
manifest and archive come from the folder and no request is made; a manifest
there with a bad URL or an older version is refused; a dev build ignores it.

Verify: `cd desktop && CGO_ENABLED=0 go test -tags purego -run Update .`. When it
passes, finish; add no more tests.

- **Model**: claude/sonnet
- **Estimate**: 3h
- **Reason**: Workflow with signing secrets plus user documentation.
- **Dependencies**: F24.2.T1, F22.1.T2
- **Files**:
  - `.github/workflows/release-desktop.yml`
  - `desktop/updates.go`
  - `desktop/updates_test.go`
  - `docs/RELEASING.md`
  - `desktop/README.md`
