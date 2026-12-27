---
type: arch
project_id: orch
version: 0.3
depends_on:
  - docs/prd/008-desktop-auto-update.md
generated_by: orch-arch
generated_at: 2026-12-26
title: Desktop in-app update — architecture
---

# Desktop in-app update — architecture

Written against `develop` at `81a2972f` (v0.41.0 plus one fix). 0.1 (2026-12-22,
`c831c2fc`) is replaced: the owner made background download and install at
quit the main path, and two of its claims were wrong (D9, D10).

## Context

**Today.** `desktop/updates.go` asks GitHub's releases API through
`internal/update` (`CheckDesktop`, `updates.go:61`), cached a day in
`~/.orch/desktop-update-check.json`, and ignores the error. The page asks it
from `shell/UpdateNotice.tsx` every 6 h (`updates.ts:11`,
`UpdateNotice.tsx:20`). Three weaknesses:

- `api.github.com` allows 60 anonymous requests an hour per public IP. When it
  is spent, the app silently learns of nothing.
- The schedule lives in the webview. The status bar's items are mounted twice
  (`statusbar/FitRow.tsx` draws them again to measure them) and the window is
  hidden in the tray for days; nothing guarantees a daily check. F22 moves the
  schedule to Go.
- An item of `FitRow` can be folded into *More*, so *vX is ready* must not be
  one.

**Release side.** On a `v*` tag, `release-desktop.yml` builds the universal
app, `desktop/scripts/sign-macos.sh` signs, notarizes and **staples the `.app`**
and zips it to `bin/orch-macos.zip`, which is uploaded to no release. Only the
DMG and its `.sha256` are. goreleaser creates the release first, so GitHub
marks it *latest* while the desktop assets are still being built (tens of
minutes; v0.41.0 carries 74.7 MB of DMG).

**What closes on an update (read from the code).** A server's daemon of another
build serves only the frozen control set; the build is the app's bundled
binary's install key, `<version>-<sha12>` (`desktop/servers.go:637`), so **every
app update changes it**. On the next connect `checkBuild`
(`internal/workspace/remote/upgrade.go:196`) lists the daemon's sessions: none,
and it is replaced silently; any, and the person is asked
(`shell/UpgradeConfirm.tsx`). Yes sends `daemon.shutdown{endSessions}`
(`internal/workspace/daemon/control.go`, `endSessions`; log line
`serve.go:387`): every terminal and conversation there ends. No leaves the
server offline with `remote.version_mismatch`: they keep running and the new
app cannot open them. Detached runs are not sessions and are never ended. The
app does not reconnect servers by itself at launch.

| Thing | At restart or quit | At the next connect to that server |
| --- | --- | --- |
| Local terminals (and what runs in them), local conversations | **close** (`ServiceShutdown`, `terminal.go`, `chat.go`) | - |
| Public links | **close** (`main.go:119`) | - |
| Unsaved files | drafts kept; those without a copy are lost (`quit.go`) | - |
| Server terminals and conversations | detach, keep running | **end**, after asking; or stay, unreachable from vX |
| Detached `orch run`, here or on a server | keep running (old binary in `~/.orch/bin/<old key>/`) | keep running |

### `pkg/updater` v3.1.0

Read in the module source (`pkg/updater/`).

- `DownloadAndInstall` streams to disk with the digest computed on the way,
  fsyncs, verifies, extracts with limits against zip-slip and escaping
  symlinks (`extract.go`, one top-level entry) and ends at *ready*. It replaces
  nothing. It removes its folder on every error and on context cancel.
- It stages in `wails-update-*` **beside the running bundle**
  (`download.go`, `resolveTarget` in `spawn.go`), not configurable.
- What is staged is known only in memory; a restart forgets it.
- `Restart` always relaunches, waits 30 s for the app, copies, `RemoveAll`s
  and renames (`helper_unix.go`, `replaceTarget`): not atomic, and no apply at
  quit.
- The only signature check is `codesign --verify --deep --strict`, after the
  swap, tolerant of a missing tool or a timeout (`validate.go`,
  `verifySignature`). No team, no `spctl`, no version check.
- With `Verification == nil` and no public key, nothing is verified
  (`verify.go`, `runVerification`).

## Decisions

- **D1 Source: an asset of each version's own release.**
  `https://github.com/Guria-Studio/orch/releases/latest/download/desktop.json`,
  uploaded **last** by `release-desktop.yml`, after the notarized archives.
  Downloads from `github.com` do not count against the API limit.
  - The price is a window: goreleaser makes each release *latest* before its
    desktop assets exist. In the last five releases they appeared 4 to 17
    minutes after publication. A 404 there only means "no app for the newest
    version yet", and the app treats it as that (D11).
  - A failed desktop build leaves apps where they are until the job is re-run
    or the next release. The workflow says so loudly (C2).
  - The manifest names its own version's archive by tag URL
    (`releases/download/vX/...`), never through `latest`, so a release published
    between reading it and downloading cannot mix the two.
  - **Withdrawing a bad release:** delete it, or mark another as *latest*
    (`gh release edit <tag> --latest`). At its next check the app reads the
    older manifest, stops offering the bad version and discards it if it was
    waiting (D11). Limits: the release now *latest* must carry `desktop.json`
    (else the app sees a 404, which changes nothing); it takes until the next
    check, and an app quit before that installs what it holds; installed apps
    never downgrade.
  - Rejected: a fixed pre-release holding only the manifest. No window, but a
    second publication step, an ordering rule of its own and a release that is
    not a version, to save minutes per release.
  - Rejected: the releases API (today's), for the limit.
  - The notice uses the manifest too. One source; the app stops calling the
    API. The CLI is unchanged.
- **D2 The manifest is not trusted, only convenient.** It is unsigned and can
  be wrong. Its URL must be under this repository's `releases/download/<version>/`;
  its digest and size must match the bytes; and the app inside must pass D5,
  including a signed version newer than the running one. A disagreement (not a
  check that gave no answer, D5) is a
  verification failure of that build: never installed, not downloaded again
  until the manifest's digest changes.
- **D3 `pkg/updater` downloads and extracts; orch does the rest.**
  - Kept: the streaming download with digest, fail-closed because orch's
    provider always sets `Verification`, the hardened extraction, progress and
    cancel. Tested upstream, no new dependency.
  - orch's own, because the package cannot: the manifest (provider), moving
    the result out of the app's folder, remembering it across restarts, the
    identity and version checks, the swap, the relaunch and the cleanup.
  - `app.Updater.Restart` is never called. `HandleHelperMode` stays inside
    `application.New`, inert without its variables.
  - Rejected: orch's own downloader and unzip. It would avoid the short-lived
    `wails-update-*` folder, but rewrite hardened extraction for no gain.
- **D4 Where it waits: `os.UserConfigDir()/orch/updates/`**
  (`~/Library/Application Support/orch/updates/`, beside `desktop.json`).
  - Not `~/Library/Caches`: macOS may purge it on a nearly full disk, and the
    download would repeat.
  - Not beside the app: a visible folder in `/Applications` for days.
  - `wails-update-*` exists beside the app only during the download. After it,
    the app is renamed into `updates/` (same volume) or copied with `ditto`
    (another volume), and the folder removed.
  - Cleanup is the app's, at startup and after a swap. It deletes only what
    orch recorded: **another Wails app in `/Applications` uses the same
    `wails-update-*` names.** The provider therefore notes, from inside
    `Download`, the one folder that appeared since the download began, and
    writes it to `state.json` before the first byte.
  - A dev build creates, reads and deletes nothing there.
- **D5 Trust, fail closed, twice** (after download; on the copy that is about
  to be swapped, since it may have waited for days in a folder other programs
  can write to):
  1. the running app's Team ID (`codesign -d --verbose=2`); none means this
     build cannot update itself;
  2. `codesign --verify --deep --strict` with the requirement
     `anchor apple generic and identifier "us.tryorch.desktop" and certificate leaf[subject.OU] = "<TEAM>" and certificate 1[field.1.2.840.113635.100.6.2.6] exists and certificate leaf[field.1.2.840.113635.100.6.1.13] exists`
     (a Developer ID Application certificate, no other one Apple issued);
  3. `spctl --assess --type execute -vv` must end 0 **and** say
     `source=Notarized Developer ID` with no `override=` line: with assessments
     turned off it accepts anything. Then nothing is installed, the reason is
     `gatekeeper-off` for Settings, and nothing is banned. Chosen over relying
     on `codesign` and the stapled ticket alone: a person without Gatekeeper
     loses the automatic install, not the safety of it;
  4. `CFBundleShortVersionString` (sealed by the signature) equals the
     manifest's version and is greater than the running one. This refuses an
     old, validly signed release offered as new;
  5. `LSMinimumSystemVersion` is not newer than this Mac's macOS
     (`sw_vers -productVersion`): a release may raise the floor, and an older
     Mac would be left with an app it cannot open. Too old is `system`: the
     update is let go, nothing is banned, and the build's `needsSystem` in
     `state.json` keeps it from being downloaded again until macOS is new
     enough. Settings says which version it needs.
  A missing tool, a timeout or any doubt is a failure: the app is not
  installed. Only a definite refusal bans the build: `codesign` ending 1 or 3,
  `spctl` 3, `plutil` 1, or a version that does not match. No answer (a
  timeout, a missing or killed tool, any other exit, the running app's team
  unreadable) is a failed attempt, tried again at the next daily check. A
  program that can
  change the copy after the check can as well change the installed app, so no
  privilege is gained.
- **D6 One swap, orch's, for quit and for Restart now.**
  - A helper: the running app's own executable, detached, with
    `ORCH_DESKTOP_SWAP=1`, the parent's PID and whether to relaunch. No paths
    come from the environment: it derives the target from its own executable
    and the rest from `state.json`. It is the same signed team as the bundle it
    changes, which macOS App Management allows.
  - It waits for the parent (up to 5 min; else does nothing), puts a copy of
    the new app beside the target as `.orch-update-<version>.app` (APFS clone,
    else `ditto`), runs D5 on **that** copy, runs **that** copy's program with
    `--self-check`, then exchanges the two folders
    with `renamex_np(RENAME_SWAP)` (`golang.org/x/sys/unix.RenamexNp`, already
    in the module graph). There is no instant without a complete app at the
    target; a crash, a kill or a power-off leaves the old or the new one.
  - Then it deletes the old app (now at the hidden path), and `updates/<version>`,
    and relaunches with `open` if asked.
  - A volume without `RENAME_SWAP` is not eligible (probed with two empty
    folders beside the app): no two-rename fallback, which has a moment with no
    app.
  - Rejected: Wails' `Restart` for *Restart now* plus orch's swap at quit (0.1,
    D6). Two mechanisms, and the one most used would be the second.
  - Rejected: swapping inside the quitting process. It would delay every quit
    and logout by the seconds D5 takes.
  - Rejected: running the helper from the staged app: it would execute code not
    yet verified.
  - The self-check. The new program prints its version and exits 0 without a
    window, settings, state, network or lock (the contract is in
    `docs/RELEASING.md`). Anything else within 30 s (it does not load, another
    version, no answer) keeps the old app, says `self-check`, and counts as a
    failed install. It runs only after D5 passed. It catches the new version
    that cannot start, the one case where deleting the old app would hurt, so
    the old one is still deleted.
  - How it is built (`internal/appupdate/swap.go`):
    - The helper holds `updates/download.lock` for the whole install, so no
      other helper, download or clean-up touches the staged app or the copy.
    - The copy is `.orch-update-<version>-<uid>.app`: another user's is never
      removed. A copy found at the start is removed and made again.
    - The copy is written to disk (`fsync`, `F_FULLFSYNC` on macOS) before it
      is verified and exchanged, and the folder after the exchange.
    - The installed app's version is read again under the running lock: if it
      is not the helper's own, someone else changed it and nothing is done.
    - The old app is removed at once, not kept until the new one has run.
    - Once the parent has ended, *Restart now* opens the app whatever came of
      the install.
    - An app owned by another user is `not-writable`.
    - A failure is told in `state.json`'s `installError`. It counts towards the
      two only when it says something of the update: not a held lock, a full
      disk, an ineligible app or a check with no answer.
- **D7 No two apps: a running lock.** `updates/running.lock`, `flock`. Every
  release app takes it **shared**, blocking, early in `main()` and holds it for
  life; the helper takes it **exclusive, without blocking**, just around the
  swap. If it cannot, an app is running: it changes nothing and the update
  stays ready. After getting its shared lock, an app compares the bundle's
  version on disk with its own; different means it was swapped while starting:
  it opens the bundle again (`open -n`, with `--orch-reopened`, which opens no
  further one) and exits.
  - Rejected: Wails' single-instance lock file: an internal of another module.
- **D8 The helper starts nothing.** `runUpdateHelperIfRequested()` is the first
  line of `main()`, before askpass, the login-shell PATH, `loadSettings` and
  every constructor. It never reads or writes `desktop.json`, and it clears its
  variables before `open`.
- **D9 Quit asks only about live server sessions.** `shouldQuit` cannot wait,
  so it uses what is in memory. The app knows of a live session on a server when
  it holds a remembered server tab (`Projects.remoteTabs`): a tab is forgotten
  when its session is closed or the app sees it end. With a ready update and at
  least one, it asks (the existing quit question with an update section and a
  third answer, *Quit without installing*). In every other case the update is
  installed with no question about it; the questions quitting asks today are
  unchanged. A session that ended while the app was not connected still counts,
  so the worst case is one question too many. *Restart now* lists servers from
  the same facts. 0.1's D10 said server sessions reattach after the restart;
  they do not (table above). **A default taken for the owner, open to their
  veto.**
  - How it is built (`internal/appupdate/manager.go`, `desktop/updateservice.go`):
    - A logout, restart or shutdown is told apart by the reason in macOS's quit
      event (`desktop/sessionend_darwin.go`). Then nothing is asked about the
      update and nothing is installed: it waits for the next quit.
    - A question the window never showed installs nothing.
    - Quitting waits 2 s at most for a download to stop.
    - "Updated to X" comes from the version of the last start (`ran` in
      `state.json`), so a DMG installed by hand says it too.
- **D10 Restart goes through the quit path.** *Restart now* approves the quit
  (`quitter.approve`) after its own dialog, which lists unsaved files too,
  marks *relaunch*, and calls `app.Quit`. The helper is spawned from the same
  `OnShutdown` hook as for a plain quit.
- **D11 Automatic policy.** The daily check, the once-per-build and no-retry
  rules of FR-12 and the free space rule live in Go, with their counters in
  `state.json`. A disk too full is not an attempt. Cancelling stops automatic
  retries of that build; the button stays. A newer build is downloaded while
  the old one stays ready, and replaces it only once verified.
  - A manifest that was read is the day's check, also when it is not newer than
    the running app. Only a 404 is quiet and is not: the next is in an hour, at
    most four requests in the 24 h that start with the first of them, then the
    next round.
  - A 404 changes nothing kept. A manifest that was read replaces what was kept:
    a ready or downloading version greater than it is cancelled and discarded
    (FR-14).
- **D12 Rehearsal without publishing.** A `workflow_dispatch` input builds two
  signed, notarized apps, `v0.0.1` and `v0.0.2`, and leaves as an artifact the
  first's DMG, the second's zip and a manifest. A release build reads
  `ORCH_DESKTOP_UPDATE_DIR` (a local folder with `desktop.json` and the zip)
  instead of the network. D5 still applies, so the variable can only install a
  newer app of the same team. Dispatch is a maintainer's action on reviewed
  code, as signing on a push to `main` already is (`desktop.yml`).
  - Rejected: pre-release tags. `parseVersion` reads three numbers only, and it
    would publish.

## Components

- **C1 Release assets** (`release-desktop.yml`, `sign-macos.sh`). Signed builds
  add `orch-desktop_<tag>_macos_universal.zip` (made with
  `ditto -c -k --norsrc --keepParent` from the stapled app: Wails restores no
  xattrs and rejects a second top-level entry) and its `.sha256`. CI unzips it
  and runs `spctl` and `stapler validate` before uploading.
- **C2 Manifest publisher** (`desktop/scripts/update-manifest.sh` and the
  `publish` job). `desktop.json` is uploaded to the tag's own release after the
  DMG and the zip, as the last step, with `--clobber`. A re-run first deletes
  the old `desktop.json`, so that during it apps see a 404, not a digest that
  disagrees, and then repairs every asset. The zip is downloaded back and
  compared before the manifest goes up. Unsigned builds, forks, pre-releases
  and dry runs publish no manifest. When a tag's desktop build or upload fails, a last job
  opens an issue naming the release and the run; the run stays red.
- **C3 `internal/update/manifest.go`.** Parse and validate the manifest, read
  it over HTTP. Replaces `DesktopReleases`, `CheckDesktop` and
  `DesktopCachePath` in `desktop.go`; `IsDesktopAsset` goes with them.
- **C4 `desktop/updates.go`.** The checker: the daily schedule in Go by wall
  clock (it wakes every 15 min, so sleep and App Nap only delay it), retry in
  an hour after a failure and the 404 rounds of D11, the last error and time, and later the bound
  `Updates` service.
- **C5 Stager** (`desktop/updatestage.go`). `pkg/updater` with orch's provider,
  one `updater.New` per download (`app.Updater` takes `Init` only once, so the
  app's own stays unused). The rest is `internal/appupdate`, outside the desktop
  module so that `go test ./...` runs it, as are C6 to C8 behind their
  `desktop/update*.go` files: the bounded download into `updates/partial-*`,
  the look over the archive before it is unpacked (only a plain `orch.app`: no
  link, so a bundle that ever gains one needs this changed first; no entry
  others may write; the program `Info.plist` names, XML, executable), the recorded
  staging folder, the move into `updates/<version>/orch.app` and `state.json`
  (written with `writeFileAtomic`). `updates/download.lock` lets one process
  download or clean at a time and `state.lock` one write the state.
- **C6 Trust** (`desktop/updatetrust.go`), D5, over an injected runner.
- **C7 Eligibility and space** (`desktop/updatelocation.go`, `_darwin.go`,
  `_other.go`). Reasons: `off-env`, `off-setting`, `dev`, `not-bundle`, `dmg`
  (`/Volumes/...` mounted read-only), `translocated`, `not-writable`, `volume`
  (no `RENAME_SWAP`), `unsigned`.
- **C8 Policy** (`internal/appupdate/policy.go`), D11; `Prefs.UpdateDownloadOff`.
- **C9 Swap and helper** (`desktop/updateswap.go`, `_darwin.go`, `_other.go`),
  D6 to D8. `go test -tags purego` on Linux runs the logic over a fake
  exchange; darwin files hold `flock`, `renamex_np`, clone.
- **C10 Window.** A shared store in `updates.ts` (the status bar item is
  mounted twice), *vX is ready · Restart now* outside `FitRow`,
  `shell/RestartConfirm.tsx`, the update section of `QuitDialog.tsx`, and
  Settings (switch, progress, last error, reason).

**Amended at F24.3** (see the head of `specs/f24-desktop-update-install.md`):
the download switch off also stops installing by itself
(`State.InstallAtQuit` is the person's choice); quit questions name the update;
no answer at install time bans nothing.

## Data model

No database change. `desktop.json`: `prefs.updateDownloadOff`.

The manifest:

```json
{"schema":1,"version":"v0.42.0",
 "url":"https://github.com/Guria-Studio/orch/releases/tag/v0.42.0",
 "archive":{"url":"https://github.com/Guria-Studio/orch/releases/download/v0.42.0/orch-desktop_v0.42.0_macos_universal.zip",
            "size":75000000,"sha256":"<64 hex>"}}
```

An unknown `schema`, a `version` that is not `vN.N.N` or a `url` that is not
that version's release page make the whole manifest invalid. An `archive` that
is missing or not understood (another address, a bad size or digest) means
announce only, never a download.

**The manifest is a frozen contract**, because installed apps cannot be
repaired remotely: the name `desktop.json`, `schema` 1, its keys, the two URL
forms and the archive's name. A breaking change ships under a new file name
while `desktop.json` keeps being published (`docs/RELEASING.md`, *The update
manifest is frozen*).

`updates/state.json`:

```json
{"checkedAt":"…","triedAt":"…","checkError":"…",
 "round":{"start":"…","tries":2},
 "manifest":{"version":"v0.42.0","url":"…","archive":{"url":"…","size":75000000,"sha256":"<64 hex>"}},
 "staging":"/Applications/wails-update-123",
 "ready":{"version":"v0.42.0","sha256":"…"},
 "installError":{"version":"v0.42.0","reason":"install","at":"…"},
 "builds":{"<sha256>":{"networkFailures":1,"retryAfter":"…","refused":"team",
                       "unanswered":"","unansweredTries":0,"cancelled":false,"installFailures":0}}}
```

`triedAt` is the last request made and `manifest` the last one read, checked
again on every read, as is `ready.version`. `retryAfter` is 24 h after the
check before a network failure or an unanswered verification: the next daily
check. Three unanswered ones end the automatic tries of that build (the
button still downloads it); they never ban it. A download the person
asks for ignores it, the three failures and a cancellation, never a refusal. The updates folder is mode 0700.
An unreadable `state.json` is an empty one (the files are verified anyway).

## Interfaces

`internal/update`:

```go
type Manifest struct{ Version, URL string; Archive *Archive }
type Archive struct{ URL string; Size int64; SHA256 string }
const ManifestURL = "https://github.com/Guria-Studio/orch/releases/latest/download/desktop.json"
func ParseManifest(b []byte) (Manifest, error)
func (c Client) Manifest(ctx context.Context, url string) (Manifest, error)
```

`desktop`:

```go
type commandRunner func(ctx context.Context, name string, args ...string) (out []byte, err error)
type verifier func(ctx context.Context, app, wantVersion, currentVersion string) error // *verifyError{Check}
// Check: "team" | "signature" | "gatekeeper" | "gatekeeper-off" | "version"

type stager struct{ /* dir, current, verify, host, client, app */ }
func (s *stager) Fetch(ctx context.Context, m update.Manifest, progress func(int)) error
func (s *stager) Ready() (version, app string, ok bool)
func (s *stager) Discard() error

func eligibility(in locationFacts) string // "" or a reason
func (p *policy) Decide(m update.Manifest, st updateState) decision // download | wait | none

type UpdateStatus struct {
    Current   string `json:"current"`
    Latest    string `json:"latest,omitempty"`
    URL       string `json:"url,omitempty"`
    Phase     string `json:"phase"` // idle | unavailable | downloading | verifying | ready | restarting | error
    Percent   int    `json:"percent,omitempty"`
    Reason    string `json:"reason,omitempty"` // eligibility code, or network | disk | checksum | team | signature | gatekeeper | gatekeeper-off | version | cancelled | install
    CheckedAt string `json:"checkedAt,omitempty"`
    CheckFailed bool `json:"checkFailed,omitempty"`
}
type ServerImpact struct{ Name string `json:"name"`; Sessions int `json:"sessions"` }
type RestartImpact struct {
    Terminals int; Conversations int; Busy int; Links int
    Unsaved []UnsavedFile; Servers []ServerImpact
}
// Bound service Updates: Status, CheckNow, Download, Cancel, Impact, RestartNow.
// Event "update", payload UpdateStatus, at most 4 a second while downloading.
```

Helper environment: `ORCH_DESKTOP_SWAP=1`, `ORCH_DESKTOP_SWAP_PID=<pid>`,
`ORCH_DESKTOP_SWAP_RELAUNCH=0|1`. Log: `updates/swap.log`.

## Testing

- **Unit (Linux and macOS):** manifest parsing; the schedule with an injected
  clock; the stager against an httptest server with the real `pkg/updater`
  (a fake `Host`); trust with a fake runner; eligibility as a pure function;
  policy tables; the swap sequence over a fake exchange; hermetic HOME
  (`hermetic_test.go`).
- **macOS CI, a real swap** (`desktop.yml`, `desktop-macos`): throwaway bundles
  in a temporary folder, ad-hoc signed, with a test-only verifier that skips
  team and `spctl`; the production requirement is checked for syntax
  (`csreq`) and must **refuse** an ad-hoc app. Cases: success; with relaunch
  (the fixture writes a marker); parent still alive; lock held; a tampered
  staged app; a read-only folder; another volume (an APFS and an HFS+ disk
  image from `hdiutil`); `SIGKILL` at each step, after which the target is a
  complete app.
- **Real signed vN to vN+1** (D12): the owner downloads the artifact and runs it
  **in a second macOS user account or a VM**: it has the real app's bundle id,
  so in the own account it would meet the running app and use its settings and
  servers. A signed build in that account points at `ORCH_DESKTOP_UPDATE_DIR`
  (`launchctl setenv`).

**Stays untested:** a real logout or power-off during the swap (only `SIGKILL`);
App Management prompts on each macOS version; another macOS user running the
same `/Applications/orch.app` during a swap (their process survives, the lock
is per user); Gatekeeper on an offline Mac; the first real download from a
release, which only happens with the release after the first one that has the
feature; the window in WKWebView.

## Risks

- **Every release now ends server sessions** for people who accept at the next
  connect, and releases are frequent. **Accepted for now:** it is what happens
  today and what the owner was told. *Mitigation:* the truth in FR-6 and FR-7,
  *Quit without installing*.
- **`pkg/updater` is new.** *Mitigation:* pinned; the stager's tests drive the
  real package, so an upgrade that changes it fails them.
- **A second account or `/Applications` owned by another admin.**
  *Mitigation:* `not-writable`.
- **`spctl` assessments disabled by the person** pass everything; the team
  requirement still holds.
- **The desktop build fails** and apps learn of nothing new. *Mitigation:* a
  red run and an issue; a re-run repairs it.
- **A release without the app becomes *latest*** by some other road, and every
  app sees a quiet 404 until the next one. The known road: a new `v*-py` tag on
  `python-legacy`, whose `release.yml` creates a release with GitHub's default
  of *latest*. That line is closed. *Mitigation:* mark the right release again.
- **Older apps** (≤ v0.41.0) keep reading the API and the DMG's name: the DMG
  asset name does not change.

## Known limits

- **Another macOS user running the same installed app** holds a lock of their
  own, not this one: their process keeps running, but the files of its bundle
  become the new version's under it.
- **The old app is not kept.** After the exchange there is no way back but
  installing the earlier DMG by hand.

## Follow-ups (not tasks)

- **Daemon compatibility between nearby builds**, so that an app update does not
  end a server's sessions: a newer app talking to the orch of a recent build
  instead of requiring its own. Its own design.

## Requirement coverage

| Requirement | Component |
| --- | --- |
| FR-1, FR-2 | C1, C2, C3 |
| FR-3, FR-4 | C5, C8, C4, C10 |
| FR-5 | D2, C6 |
| FR-6, FR-7 | C4, C9, C10, D9, D10 |
| FR-8 | C9 (relaunch), `localorch.go` unchanged |
| FR-9 | C7 |
| FR-10 | C3, C4, D11 |
| FR-11, FR-12 | C8, C7 |
| FR-13 | C5, C9, D6, D7 |
| FR-14 | C4, D1, D11 |
| NFR-1 to 4 | D3, D2, C10 |
| NFR-5 to 7 | F22, F24; D12 |

## Work breakdown

- **F22** (M1) Release assets and manifest; the app's check reads it, daily,
  from Go. Releasable alone.
- **F23** (M2) Download, verify, keep, and the rules for when. Not yet wired to
  run by itself, so releasable.
- **F24** (M3) The swap and helper, the CI that really swaps, the service that
  turns it all on, the window, and the rehearsal. **No release between F24.2
  (the service) and F24.3 (the window).**

The specs are `specs/f22-desktop-update-releases.md`,
`specs/f23-desktop-update-download.md` and
`specs/f24-desktop-update-install.md`.
