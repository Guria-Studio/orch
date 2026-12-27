---
type: prd
project_id: orch
version: 0.3
generated_by: orch-prd
generated_at: 2026-12-26
title: Desktop in-app update
---

# Desktop in-app update

## Changes in 0.3 (2026-12-26)

- The manifest is an asset of each version's own release, read through
  `releases/latest`; there is no separate release for it (FR-1, FR-10, FR-14).
- Quitting with a waiting update asks only when the app knows of live sessions
  on a server (FR-7). **A default taken for the owner, open to their veto.**
- Server sessions ending on an app update is accepted for now, as today.

## Changes in 0.2 (2026-12-26)

Owner decisions of 2026-12-26. They replace the non-goal of 0.1 (2026-12-22),
*"Downloading or installing without being asked. The update is offered, never
applied on its own"*:

- The app downloads a newer version by itself, in the background, **on by
  default**. *Settings › General › Updates* can turn the automatic download
  off; then the button-driven flow applies. The *Update check* switch and
  `ORCH_NO_UPDATE_CHECK` still turn everything off.
- A downloaded and verified update shows *vX is ready* with **Restart now** in
  the status bar. If the person ignores it, it is installed when they quit the
  app. orch never closes the app for them.
- A server's orch is upgraded at the next connection to it, through the flow
  that exists today.
- Nothing is released until the owner says so.

Also new, found by using v0.41.0: an update is not a plain restart (the
servers' sessions are affected, FR-6), and the check cannot depend on
`api.github.com` (FR-10).

## Problem

The desktop app knows when it is out of date and stops there: the status bar
says *orch vX is available* with a link to the release page. The person
downloads a DMG, mounts it, drags the app over the old one and relaunches.
`orch upgrade` does not help: it leaves alone the orch the app unpacks under
`~/.orch/bin/`, so both stay old until that is done by hand. Releases are
frequent (several in one day), so people run versions behind the fixes they are
told about.

The check itself is also fragile. It asks `api.github.com`, which allows 60
requests an hour per public IP address, shared by everyone on the network. When
that is spent, the app silently learns of no release.

## Users

- **The person on the desktop app.** Wants to be on the current version without
  doing anything, without losing open work by surprise.
- **The maintainer cutting a release.** Tags `v*` and lets CI publish. Wants no
  extra manual step and no new secret.

## Goals

- **G1** A person on a release build gets the newest release with no action but,
  at most, one press.
- **G2** The app is never replaced by anything but the signed, newer orch app
  published by this project. When that cannot be verified, the installed app
  stays as it was.
- **G3** Nothing the person has open is closed without them being told exactly
  what closes, what closes later, and what keeps running.
- **G4** A failed or interrupted update never leaves a broken or missing app.

## Non-goals

- Closing or restarting the app on its own.
- An orch-owned release signing key: trust is the checksum and Apple's code
  signature (operator decision, 2026-12-22).
- Wails' own update window; the flow lives in orch's status bar and Settings.
- Windows and Linux.
- Downgrades, delta updates and beta channels.
- Updating the CLI on the PATH. Servers keep today's install flow.
- Keeping a server's sessions reachable from a newer app. The server's daemon
  is replaced as today (arch 002); changing that is its own feature.
- Detecting metered networks. The person turns the automatic download off.
- Replacing the DMG: it stays the way to install the first time.

## Functional requirements

- **FR-1 Releases carry an installable app and a manifest.** Every signed `v*`
  release carries, besides the DMG, a zip of the same signed, notarized and
  stapled app with its `.sha256`, and the update manifest, itself an asset of
  that release and the last one uploaded, names it. A release whose desktop
  build fails has no manifest, the workflow fails loudly, and apps stay where
  they are until the job is re-run or the next release.
  *Acceptance:* after a tag's workflow finishes, `shasum -a 256` of the zip
  equals the manifest's value; the app in it passes
  `spctl --assess --type execute`. A failed build leaves a red run and an
  issue saying so.
- **FR-2 Unsigned releases are not offered.** A release whose app is not signed
  gets no manifest, so nothing is announced or downloaded. A manifest without
  an archive is only announced, with its link.
  *Acceptance:* with a manifest without an archive, the status bar shows the
  version and its link and nothing is downloaded; an unsigned build publishes
  no `desktop.json`.
- **FR-3 Automatic download.** When a newer installable release is found and
  *Download updates automatically* is on (the default), the app downloads and
  verifies it in the background, without any dialog or window.
  *Acceptance:* with a newer release, nothing is pressed and the status bar
  ends at *vX is ready*.
- **FR-4 Manual download.** With that switch off, nothing of the release is
  downloaded until the person presses **Install and restart** (status bar or
  Settings). The download shows its percent and can be cancelled. When it is
  verified, the dialog of FR-6 opens. Turning the switch off cancels a download
  in progress.
  *Acceptance:* switch off: no request for any asset until the press; cancel
  leaves no partial file.
- **FR-5 Verification, before it is offered and again before it is installed.**
  The download matches the manifest's size and SHA-256; the app is signed by
  the same developer team as the running app, is orch's app (bundle id),
  passes Gatekeeper's assessment, and its signed version is the manifest's and
  **newer** than the running one.
  *Acceptance:* a wrong checksum, another team, a modified file or an older or
  equal version each leave the installed app untouched and are named in
  Settings, with the link.
- **FR-6 The truth about what closes.** The dialog of **Restart now** names:
  - what closes now: this Mac's terminals, this Mac's conversations (and how
    many are in the middle of a turn), public links, and unsaved files whose
    text has no copy;
  - what happens to servers: their terminals and conversations keep running
    until the next connection, where vX replaces the orch there, which **ends
    them**. orch asks first; until the person agrees, vX cannot open them;
  - what keeps going: detached `orch run`s, here and on servers.
  It offers **Restart now** and **Later** (installed when you quit).
  *Acceptance:* with two local terminals, one local conversation and one
  server terminal, the dialog names each in the right group; **Later** leaves
  everything open.
- **FR-7 Install at quit.** A ready update is installed when the app quits, by
  any way of quitting, without relaunching. The next launch is vX. Only when
  the app knows of live sessions on a server does quitting first say the
  sentence of FR-6 about servers and offer **Quit and install**, **Quit without
  installing** and **Cancel**. In every other case it installs with no question
  about the update. *Restart now* goes by the same facts for its servers. (A
  default taken for the owner, open to their veto.)
  *Acceptance:* ready, ⌘Q, open again: vX. With a live server session, ⌘Q asks;
  *Quit without installing* reopens the old version.
- **FR-8 After an update** the app runs as vX and uses the orch bundled with it.
  *Acceptance:* *Settings › About* shows vX and an orch under
  `~/.orch/bin/<vX>-<sha12>/`.
- **FR-9 When the app cannot replace itself** (dev or unsigned build, not in an
  app bundle, on a mounted DMG, translocated, folder not writable, or a volume
  that cannot swap two folders in one step) nothing is downloaded and Settings
  says why in one line. The release link stays.
  *Acceptance:* the app opened from the mounted DMG shows the reason and no
  download happens.
- **FR-10 The check.** Once a day, whether the app was just opened or has been
  open for weeks, with its window shown or hidden, it reads one small file of
  the newest release on `github.com`, not the rate-limited API. A manifest that
  is read is that day's check, also when it is not newer than the running app.
  When the newest release has no manifest yet (a 404), the app says nothing,
  does not count it as today's check, and asks again about an hour later, at
  most four times in 24 hours. Any other failure says so in *Settings* with its
  time, and tries again in an hour.
  *Acceptance:* with `api.github.com` refusing, a newer release is still found;
  with the clock advanced a day, a second check happens without reopening; a
  404 shows no error and is asked again in an hour, no more than four times in a
  day.
- **FR-11 Off switches.** `ORCH_NO_UPDATE_CHECK` or *Update check* off: no
  check, no download, no offer, nothing installed at quit, and anything already
  downloaded is deleted. A dev build does none of it and touches no update
  files. **Check now** keeps working when only the switch is off, and offers
  the link.
- **FR-12 Disk and repetition.** A download starts only with at least 800 MB
  free (more for a much larger app: four times the archive plus 500 MB) on the
  app's volume and on the home volume. Each version is downloaded successfully
  at most once. A failed automatic attempt is quiet, shows in Settings, and is
  not tried again before the next daily check; after three network failures, or
  one verification failure, that build is not tried again. A newer version
  replaces the one waiting, only once the newer one is verified.
- **FR-13 Surviving interruption.** A crash, a forced quit, logout or power-off
  between *ready* and *installed* keeps the download: the next launch verifies
  it again and offers it. An interrupted installation leaves the old or the new
  app complete. Quitting and reopening at once never gives two apps or a broken
  one.

- **FR-14 Withdrawing a release.** When the maintainer deletes a bad release,
  or marks another as *latest*, the app stops offering the bad version at its
  next check and discards it if it was waiting. This needs the release that is
  now *latest* to carry a manifest. Installed apps never downgrade.
  *Acceptance:* ready vB, then the newest release's manifest says vA < vB:
  quitting does not install vB.

## Non-functional requirements

- **NFR-1** *(constraint, operator)* No new third-party dependency.
  `github.com/wailsapp/wails/v3/pkg/updater` does the download, digest check
  and archive extraction. orch does what it does not (arch, D3). Changed from
  0.1: the swap is orch's own.
- **NFR-2 Security.** Downloads only from
  `https://github.com/Guria-Studio/orch/releases/download/`. No new signing
  secret.
- **NFR-3 Privacy.** The new requests are the manifest (daily, up to four
  times while the newest release has none) and, when downloading, the archive. Nothing about the person, the Mac or the projects
  is sent.
- **NFR-4 UI.** The app's own components, in en, es and pt. No separate window.
- **NFR-5 Docs.** `desktop/README.md` (*Network calls*, which today promises
  nothing is installed) and `docs/RELEASING.md`, updated in the same PR as what
  they describe.
- **NFR-6 Tests.** Everything is tested without the network and without the
  installed app; a real swap of a throwaway app runs on macOS CI; each test is
  seen failing against the bug it covers (review checklist rule 24).
- **NFR-7 Rehearsal.** A real signed vN to vN+1 update can be tried before a
  release, publishing nothing.

## Assumptions

- Only the newest release is offered; skipping versions is fine.
- Pre-releases are never offered.
- v0.41.0 and earlier have no install step: reaching the first version with
  this feature is one last manual DMG install. The first real in-app update is
  the release after it.

## Milestones

- **M1** Releases carry an installable app and a manifest, and the app's notice
  reads the manifest: FR-1, FR-2, FR-10.
- **M2** The update is downloaded and verified and waits: FR-3 to FR-5, FR-9,
  FR-11, FR-12.
- **M3** It is installed, at quit or with Restart now: FR-6 to FR-8, FR-13,
  NFR-7.

The automatic download is switched on only with M3. Every merge to `develop`
is releasable except between the service (F24.2) and its window (F24.3): **no
release between them**.
