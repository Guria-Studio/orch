# Releasing `orch`

Two release lines share this repo's tag namespace, distinguished by tag
suffix rather than prefix (see the note on why, below).

| Tag shape | Builds | Workflow |
|---|---|---|
| `v*-py` | The archived Python wheel | `.github/workflows/release.yml` **on the `python-legacy` branch** |
| `v*` (no suffix) | The Go binary | `.github/workflows/release-go.yml` |
| `v*` (no suffix) | The macOS desktop app (DMG, and, signed, its update zip and `desktop.json`), attached to the same release | `.github/workflows/release-desktop.yml` |

Since G7.5 `main` has no Python tree and no `release.yml`. A tag push runs the
workflows of the commit it points at, so a `-py` tag cut from `python-legacy`
still builds with that branch's own `release.yml`; nothing on `main` is
involved.

## Why a suffix, not a prefix

The Python line froze at `v0.11.0-py` (ADR-G0) — that tag already exists,
already has a release attached to it, and is what `python-legacy` points
at. Continuing the Python series with a `-py` suffix keeps that tag's
own shape as the pattern (`v0.11.0-py`, `v0.11.1-py`, …) rather than
inventing a second one after the fact. The Go binary picks up the bare
`v*` series where Python's numbering left off before the freeze — the
next tag is `v0.12.0`, not `v1.0.0` — so `git tag --list 'v*' --sort=v:refname`
still reads as one continuous version history for the project, with the
freeze point visible as the moment `-py` tags start appearing alongside
it rather than the numbering resetting.

A distinct prefix (`go-v*`) was considered and rejected: one product,
one series. The suffix says "this is the frozen line," which is the
thing actually worth calling out — a Go release isn't a parallel product,
it's what the numbering was always going to become.

**`.github/workflows/release.yml`'s trigger is `tags: 'v*-py'`,
`release-go.yml`'s is `tags: 'v[0-9]*'` — and release-go.yml's job also
checks `!endsWith(github.ref, '-py')` explicitly at runtime.** The glob
alone doesn't exclude `-py` tags (`v0.11.0-py` matches `v[0-9]*` too,
since `*` matches the suffix); the runtime check is the real guard against
both workflows firing on the same tag. If you ever see both fire on one
push, that check has a bug — file it as a bug in this doc, not a reason
to trust the glob alone next time.

## Cutting a Go release

Before tagging, run `orch doctor --smoke` on a machine with the CLIs
installed and logged in: it dispatches one real task to each (a few cents)
and fails on an adapter a CLI update broke, which no test with captured
output can see (#437).

```bash
git tag v0.12.0
git push origin v0.12.0
```

Pushing the tag triggers `release-go.yml`, which:

1. Runs `make web` (builds the operator SPA `internal/dashboard` embeds —
   skipping this ships a binary whose dashboard is the placeholder, not a
   real one).
2. Cross-compiles `linux`/`darwin` × `amd64`/`arm64` (four binaries, no
   cgo — `modernc.org/sqlite` is pure Go) via `goreleaser`.
3. Archives each as a `.tar.gz`, computes `checksums.txt`, and attaches
   both to a new GitHub Release under that tag.
4. Attests the build provenance of every archive and of `checksums.txt`
   (`actions/attest-build-provenance`): a Sigstore-signed statement, stored
   with the repository's attestations, that this workflow built those exact
   bytes from that tag. Only the `goreleaser` job holds `id-token: write`
   and `attestations: write`; the workflow's default is `contents: read`.
   See [Verifying a release](#verifying-a-release).
There is no Homebrew tap: it was dropped for the launch (the author's
decision, #442), and `.goreleaser.yaml` has no `brews:` block, so a release
needs no secret beyond the workflow's own `GITHUB_TOKEN`. Users install with
`scripts/install.sh`, a release tarball, or `go install` (CLI only — it
builds without the web bundles).

### Release notes, and critical releases

goreleaser fills the release body with GitHub's generated notes, one line
per merged PR (`changelog.use: github-native`). Those notes are not only for
people reading GitHub: every orch at a terminal shows the first items of each
newer release's notes when it tells the user a release is out, and
`orch upgrade` shows them before installing (`internal/update`). So:

- Write PR titles as the change a user would notice. They become the notes.
- For a release worth explaining, edit the notes after it publishes
  (`gh release edit vX.Y.Z --notes-file notes.md`). Put the most important
  items first as a `-` list; the notice shows the first three of each
  release.
- **Critical releases.** When a release fixes something users must not keep
  running (a run that exits with work left, data loss), add this line
  anywhere in its notes:

  ```
  <!-- orch:critical -->
  ```

  It does not render on GitHub. Every older orch then refuses to start
  `orch run`, `orch bench` and `orch dashboard` until the user runs `orch upgrade` (or
  passes `--skip-update-check`). Other commands keep working. Use it rarely:
  a gate that fires for every patch teaches people the flag. Clients cache
  the release list for up to 24 hours, so the gate reaches everyone within a
  day.

Nothing publishes on an ordinary push or PR — only an actual `v*` tag
push triggers a real release. Every other event (PR, push to `main`)
only runs the dry-run job in `.github/workflows/go.yml`
(`goreleaser release --snapshot --clean`, which skips every publish
step — no GitHub release, no checksums uploaded
anywhere) so a broken `.goreleaser.yaml` or build fails a PR check
immediately instead of at the next real tag.

## The collector of error reports

Published programs send [error reports](TELEMETRY.md#error-reports) to one
address, a DSN, held in the repository **variable** `ORCH_REPORTS_DSN`
(Settings → Secrets and variables → Actions → *Variables*). It is a variable
and not a secret: it is inside every published program. One address serves the
terminal, the servers, the app and its window; `tags.component` tells them
apart.

The value is `https://<key>@<host>[/<path>]/<project number>`, as the collector
shows it, with nothing around it: no quotes, spaces or line break. The key is
letters and digits, at most 64.

It is compiled in (`-X …/internal/telemetry/choice.destination`) only by the
build of a `v*` tag, and by the app's `reports` [dry run](#dry-run):

| Program | Where |
|---|---|
| The CLI tarballs | `.goreleaser.yaml`, fed by `release-go.yml` |
| The desktop app | `desktop/build/darwin/Taskfile.yml`, fed by `release-desktop.yml` |
| The four server builds inside the app | `desktop/Taskfile.yml` (`build:server`) |

Pull requests, the other dry runs, forks (they do not get the repository's
variables), `make build`, `go install` and development builds have none.

**What the release checks** (`scripts/reportsdsn`), before publishing:

| Variable | What happens |
|---|---|
| Not set | A warning on the run, and the release goes out with no address: nothing is sent unless a person names their own collector |
| Not a DSN | Both release workflows stop before building |
| Set | Every program built (four tarballs; the app's two architectures and its four server builds) must carry it, and one that runs on the runner is asked `orch telemetry status --json`: its `reason` must be `no-notice`, so the address is there, is accepted, and the program counts as a release (a pre-release tag such as `v1.2.3-rc1` does not: it carries the address and never reports, and `dev-build` is accepted for it). A failure in the CLI publishes nothing; in the app, no app asset |

The app itself is only read, never run. The check reads bytes, which is why
every release build has `-trimpath`: without it Go writes the linker flags into
the program, and the address would be found there even if `-X` had named no
variable.

The checks show that a program carries the address, not that the collector
takes reports there. Before the first release with an address, send one and
look at it in the collector: no IP address, no machine name.

[TELEMETRY.md](TELEMETRY.md#the-orch-collector) says that published builds from
v0.43.0 on carry the address, who runs the collector, how long it keeps reports
and where to write. When one of those changes, change the page before tagging.

**Deleting one installation's reports.** The collector's screen cannot do it:
there is no delete for one event, and an issue groups many people's, so deleting
it removes theirs too. It takes SQL in the collector's Postgres, typed in
`psql` (`-c` does not expand the variable). This is read from GlitchTip 7.0.3's
source and has **not been run on a live one**. Look first:

```sql
\set n 'INSTALL_NUMBER'
SELECT
  (SELECT count(*) FROM issue_events_issueevent WHERE data->'user'->>'id' = :'n') AS events,
  (SELECT count(*) FROM issue_events_issuetag WHERE tag_value_id IN
     (SELECT id FROM issue_events_tagvalue WHERE value = :'n')) AS tag_rows,
  (SELECT count(*) FROM issue_events_tagvalue WHERE value = :'n') AS tag_values;
```

Then delete, in one transaction:

```sql
BEGIN;
DELETE FROM issue_events_issueevent WHERE data->'user'->>'id' = :'n';
DELETE FROM issue_events_issuetag WHERE tag_value_id IN
  (SELECT id FROM issue_events_tagvalue WHERE value = :'n');
DELETE FROM issue_events_tagvalue WHERE value = :'n';
COMMIT;
```

Retention drops events and tag rows but not `issue_events_tagvalue`, so run it
when asked even if the reports are older than that. It does not reach database
backups, nor the archived copies GlitchTip makes if
`GLITCHTIP_ENABLE_DUCKDB` is on (it is off by default).

## Desktop app (macOS)

The same `v*` tag push also runs `.github/workflows/release-desktop.yml`,
which builds `desktop/` on a macOS runner and attaches the app to the release
`release-go.yml` creates. It runs the workflow file of the tagged commit, so
it starts with the first tag cut after `desktop/` reaches `main` (it lives on
`develop` until then).

1. Packages `orch.app` **universal** (arm64 + amd64 in one binary,
   `wails3 task darwin:package:universal`, the same target as
   `desktop.yml`). One DMG serves every Mac: nobody has to know their
   architecture, the update notice has one asset to look for, and the app's
   bundled orch builds already cover both architectures. The price is a
   larger download (the app binary twice).
2. Stamps the tag everywhere: `-X main.version`, the four bundled server
   builds and `Info.plist` (`CFBundleShortVersionString` and
   `CFBundleVersion`, numeric: `v0.31.0` → `0.31.0`, by
   `desktop/scripts/stamp-version.sh`; the template keeps `0.0.0`). A step
   checks the packaged `Info.plist`, that the binary is universal, and that
   the bundled orch answers `orch version <tag>`.
3. Signs and notarizes it when the Apple secrets below exist (only for a
   tag's build), with `desktop/scripts/sign-macos.sh`, in this order:
   checks the certificate is a *Developer ID Application* one (below); signs
   the two **darwin** orch builds the app carries
   (`Contents/Resources/server/orch_darwin_{amd64,arm64}.gz`: unpacked,
   signed with hardened runtime and a secure timestamp, gzipped again) and
   rewrites `SHA256SUMS` for the signed bytes (the app checks what it
   unpacks against it); signs the app; verifies the nested code
   (`codesign --verify --deep --strict`, and runtime + timestamp + identity
   on each darwin server build) before submitting; notarizes and staples.
   The linux builds stay unsigned. Then makes the DMG and signs, notarizes
   and staples it too (`desktop/scripts/sign-macos.sh --dmg`).
4. Waits for the tag's GitHub release (goreleaser makes it with
   `GITHUB_TOKEN`, which fires no `release` event, so the workflow listens to
   the tag push itself and polls for up to 30 minutes), then uploads the
   assets below (`desktop/scripts/publish-release.sh`).

### What a release carries

| Asset | What it is | When |
| --- | --- | --- |
| `orch-desktop_<tag>_macos_universal.dmg`, `.sha256` | The app, to install by hand | every release (`_UNSIGNED` without the Apple secrets) |
| `orch-desktop_<tag>_macos_universal.zip`, `.sha256` | The same signed, stapled app, for the in-app update | signed builds |
| `desktop.json` | The update manifest: version, release page, and the zip's URL, size and SHA-256 | signed builds of a `vN.N.N` tag, in `Guria-Studio/orch`, on a release not marked pre-release |

The zip is made from the app after notarization and stapling
(`desktop/scripts/update-archive.sh`). It passes the check the app applies
before unpacking (`internal/appupdate`, `Inspect`, run by
`internal/appupdate/checkarchive`): `orch.app` alone, no links or AppleDouble
files, nothing others may write, and a main program its owner can run. The copy
extracted from it also passes `codesign`, `spctl` and `stapler`. A zip that
fails any of these is not published, and the DMG still is. Apps read
`https://github.com/Guria-Studio/orch/releases/latest/download/desktop.json`;
the URL inside it names that version's own zip, never `latest`.

`desktop.json` is uploaded **last**: the job first deletes the release's old
one, uploads the DMG and the zip, downloads the zip back and compares it with
the manifest, and only then uploads the manifest. goreleaser marks the release
*latest* before these assets exist, so for some minutes apps get a 404, which
they read as "nothing yet" and ask again later.

### Reading a window error's position

An error report from the app's window says where in the built code it happened,
as `assets/<name>.js`, line and column. The app carries no sourcemaps: the
build moves them out (`desktop/frontend/scripts/sourcemaps.mjs`) and the
workflow keeps them as the artifact `orch-desktop-sourcemaps-<tag>`, for 90
days, the longest GitHub keeps one. With the report's version:

```bash
run=$(gh run list --workflow release-desktop.yml --branch v0.43.0 --json databaseId -q '.[0].databaseId')
gh run download "$run" -n orch-desktop-sourcemaps-v0.43.0 -D /tmp/maps-v0.43.0
node desktop/frontend/scripts/sourcemaps.mjs /tmp/maps-v0.43.0 assets/index-AbC123.js:1:4567
# src/shell/Pane.tsx:42:7
```

### The update manifest is frozen

Installed apps cannot be repaired remotely: what the first app with the update
check reads, every later release has to keep publishing. Frozen:

- the name `desktop.json` and the address
  `releases/latest/download/desktop.json`;
- `"schema":1` and the keys `version` (`vN.N.N`), `url`, `archive.url`,
  `archive.size`, `archive.sha256`;
- `url` = `https://github.com/Guria-Studio/orch/releases/tag/<version>`;
- `archive.url` =
  `https://github.com/Guria-Studio/orch/releases/download/<version>/orch-desktop_<version>_macos_universal.zip`.

A breaking change ships under a **new file name**, and `desktop.json` keeps
being published for the apps that read it. Adding a key is not breaking: apps
ignore keys they do not know. An app that finds a newer version and does not
understand its `archive` still announces it, with a link to the release page,
and downloads nothing. `TestManifestContractIsFrozen` and
`TestParseManifestFromTheReleaseScript` (`internal/update`) fail when the
constants or the script's output change.

### The archive check may not loosen alone

`checkarchive` applies the `Inspect` of the tag being released. The apps that
download the archive apply the `Inspect` they were built with. Loosening it
(accepting a link, say) makes the release pass here and be refused by every
installed app. Do not do it without a plan for those versions: first ship the
looser check, wait until the installed apps have it, or publish under a new
manifest name. Tightening is free. `TestInspect` and
`TestInspectRefusesAppleDoubleFiles` (`internal/appupdate`) hold the current
refusals.

### The self-check flag is frozen

Before an installed app puts a newer one in its place, it runs the new one's
program (`CFBundleExecutable`) with `--self-check`. Every release has to:

- answer it first thing, before a window, settings, state, the network or any
  lock, whatever its environment says (the helper's own variables are set);
- print its version, the release tag (`v1.2.3`), on a line of its own, and
  exit 0 within 30 seconds.

A release that does not is never installed by the apps already out there. The
release workflow asks a tag's app before it writes the manifest
(`desktop/scripts/self-check.sh`): a wrong answer leaves the run red, the DMG
published and no `desktop.json`.
`TestSelfCheckContract`, `TestDesktopAnswersTheSelfCheck` and
`TestMainStartsWithTheHelper` (`internal/appupdate`) fail when the flag or
`main()` stop keeping it.

Raising `LSMinimumSystemVersion` (`desktop/build/darwin/Info.plist`) is safe:
an older Mac does not install that release, and Settings says which macOS it
needs.

### Rehearsing an update (before the first release that installs one)

Fixtures stand in for signing, Gatekeeper's first run and the exchange of a
real app. The rehearsal tries them with two signed test versions, v0.0.1 and
v0.0.2. It publishes nothing: no tag, no release, no asset, so `latest` does
not move. **Ask the owner before running it** (it uses the signing secrets).

**Do not tag v0.0.1 or v0.0.2.** A `v*` tag starts the release workflows. The
release workflow signs tags only, so the rehearsal needs a workflow of its own,
added for the occasion as `.github/workflows/rehearsal-desktop.yml`.
`workflow_dispatch` works only for a workflow that is on the default branch.

```yaml
name: rehearsal-desktop
on:
  workflow_dispatch:
    inputs:
      ref: { description: 'Branch to build', required: true }
permissions:
  contents: read
jobs:
  build:
    runs-on: macos-latest
    timeout-minutes: 90
    steps:
      # The checkout, Go, pnpm, Node, `make web` and wails3 steps of
      # release-desktop.yml's `package` job, with `ref: ${{ inputs.ref }}`.
      - name: Build, sign and check both versions
        env:
          MACOS_CERT_P12: ${{ secrets.MACOS_CERT_P12 }}
          MACOS_CERT_PASSWORD: ${{ secrets.MACOS_CERT_PASSWORD }}
          MACOS_SIGN_IDENTITY: ${{ secrets.MACOS_SIGN_IDENTITY }}
          APPLE_API_KEY_P8: ${{ secrets.APPLE_API_KEY_P8 }}
          APPLE_API_KEY_ID: ${{ secrets.APPLE_API_KEY_ID }}
          APPLE_API_ISSUER: ${{ secrets.APPLE_API_ISSUER }}
        run: |
          set -eu
          mkdir -p dist
          for v in v0.0.1 v0.0.2; do
            (cd desktop && ORCH_DESKTOP_VERSION=$v wails3 task darwin:package:universal)
            sh desktop/scripts/sign-macos.sh
            sh desktop/scripts/self-check.sh desktop/bin/orch.app $v
            sh desktop/scripts/update-archive.sh desktop/bin/orch.app "dist/orch_$v.zip" --verify
          done
      - uses: actions/upload-artifact@cf430e030ddbb5b0abf93d22962f4752f3646cd9 # v7.0.2
        with: { name: rehearsal, path: dist/, retention-days: 3 }
```

Run it **in a second macOS user account or a VM**: the test builds have the real
app's bundle id, so they share its settings and servers. The app has no way to
read a manifest from a folder (F24.4 of `specs/f24-desktop-update-install.md`
is not built), so v0.0.2 is put where a download would have left it. The
download itself is not rehearsed.

1. Unzip v0.0.1 into `~/Applications` (`ditto -x -k orch_v0.0.1.zip
   ~/Applications`) and open it. Within 30 seconds, before its first check,
   turn off *Settings > General > Updates > Download updates automatically*, or
   it downloads the real latest release. Quit.
2. Put v0.0.2 in place, with the app closed:

   ```sh
   up="$HOME/Library/Application Support/orch/updates"
   mkdir -p "$up/v0.0.2"
   ditto -x -k orch_v0.0.2.zip "$up/v0.0.2"
   printf '{"ready":{"version":"v0.0.2","sha256":"%s"}}\n' \
     "$(shasum -a 256 orch_v0.0.2.zip | cut -d' ' -f1)" > "$up/state.json"
   ```

3. Open the app. Check: the status bar says *v0.0.2 is ready*, Settings says it
   will not install by itself. Quit: it stays v0.0.1.
4. Press *Install when I quit*, quit, open: it is v0.0.2 and says it was
   updated.
5. Repeat from step 1 and press *Restart now* instead: the app comes back by
   itself. With a server session open, check that quitting asks with the three
   choices.
6. Log out with a ready update chosen: the logout is not held, nothing is
   installed, the next quit installs it.
7. On any surprise keep `updates/swap.log`. Clean up by removing
   `~/Applications/orch.app` and the `updates` folder, or the whole account,
   and remove the rehearsal workflow.

### A release without the app: repair or withdraw

**Repair.** When the build or an upload fails, the run is red and its last job
opens the issue *The macOS app of \<tag> was not published* (or comments on the
open one). The release then has no `desktop.json`. When only the update zip or
its manifest failed, the DMG is published anyway; when the signature or the
notarization failed, nothing is. Use *Re-run failed jobs* on
the run (`gh run rerun <run-id> --failed`): every asset is uploaded again and
the manifest last. When the run is too old to re-run, and this workflow is on
`main`: `gh workflow run release-desktop.yml -f ref=<tag> -f publish=true`.

**Withdraw a bad release.** Delete it, or mark another as *latest*
(`gh release edit <tag> --latest`). **The release made latest must carry
`desktop.json`**, or apps see a 404 and keep what they had. An app learns of it
at its next check, and installed apps never downgrade: to get a fix to those
that already updated, publish a newer version.

Do not enable immutable releases for the repository: these assets are added
after the release is published.

With some of the signing secrets set and others missing, the run fails and
publishes nothing. A tag's run and a repair dispatched for the same tag never
run at once.

**Until the secrets exist** (none of the six) the DMG is published anyway, ad-hoc signed and
named `orch-desktop_<tag>_macos_universal_UNSIGNED.dmg`, and a paragraph is
appended to the release notes (marked `<!-- orch:desktop-unsigned -->`, no
list item, so the notes' highlights stay the PRs') telling users that macOS
blocks it on first open and how to open it anyway. An unsigned release has no
zip and no `desktop.json`, so the app's update check does not learn of it.
Apps up to v0.41.0 read the releases API instead, where the DMG's name makes a
release count, signed or not.

### Dry run

A pull request to `develop` or `main` that touches what the DMG is made from
(`release-desktop.yml` itself, `desktop/build/**`, `desktop/scripts/**`,
`desktop/Taskfile.yml`, `desktop/go.mod`/`go.sum`, `cmd/orch/**`,
`scripts/reportsdsn/**`) runs the
package job as a dry run: it versions the build with `git describe` (e.g.
`v0.33.0-12-gabc1234`, stamped `0.33.0`), packages it universal, runs every
check (`Info.plist` version, `lipo` universal, the bundled orch's
`--version`), makes the update zip (entry checks only) with a `v0.0.0`
`desktop.json`, makes the DMG and leaves them as the run's artifact
(`orch-desktop-dmg`, 3 days). It never signs (signing is tag-only, and a
pull request sees no secrets) and never publishes: the `publish` job is
skipped. A newer push to the same pull request cancels the older run. The
app's Go code alone does not trigger it: `desktop.yml` already packages
`orch.app` on every desktop pull request.

`workflow_dispatch` (Actions → *Release desktop app* → *Run workflow*, or
`gh workflow run release-desktop.yml`) only exists once this file is on the
default branch, `main`. While `desktop/` lives on `develop`, GitHub does not
offer it and `gh workflow run ... --ref develop` fails: the pull request
above is the only dry run. Once it is on `main`: with `publish` off (the
default) it packages from the branch it runs on (or `ref`), runs every check
and leaves the same files as the run's artifact (14 days); nothing is uploaded
and, for a branch, no secret is read. With `ref` set to an existing tag and
`publish` on, it (re)attaches that tag's assets, replacing those of the same
name (a tag older than the in-app update gets the DMG only) (`gh workflow run release-desktop.yml -f ref=v0.31.0 -f publish=true`).

**With the collector's address** (`reports`, off by default), to see before a
tag that the app and its four server builds take `ORCH_REPORTS_DSN`:

```sh
gh workflow run release-desktop.yml --ref develop -f reports=true -f publish=false
```

The workflow file must be on `main` for the command to exist; `--ref develop`
runs `develop`'s copy and builds it (or `-f ref=<branch or tag>`). With
`publish` on too the run fails at once. The build is stamped with
`git describe --tags --long` (e.g. `v0.42.0-12-gabc1234`, or `v0.43.0-0-gabc1234`
on a tagged commit): no release, so it **carries the address and sends
nothing** (`orch telemetry status` says `dev-build`, which the run checks). It
is not signed and not published; its artifact holds the address, as every
published program does. A missing variable fails the run.

### Turning on signing and notarization

Needs a paid Apple Developer Program membership (USD 99 a year; an
individual or an organization account; the Account Holder creates the
certificate). Then, once:

1. **Developer ID Application certificate.** In Xcode (Settings → Accounts →
   Manage Certificates → + → *Developer ID Application*) or at
   developer.apple.com → Certificates → + → *Developer ID Application*
   (with a CSR from Keychain Access). Only the team's **Account Holder** can
   create it: for anyone else the *Developer ID Application* option is
   greyed out. Export it **with its private key** from Keychain Access as a
   `.p12` with a password. Not "Apple Development", not "Apple
   Distribution", not "Mac App Distribution": they sign without complaint,
   but the notary rejects the app ("not signed with a valid Developer ID
   certificate") and Gatekeeper blocks it outside the App Store. To tell
   which one you have, `security find-identity -v -p codesigning` lists the
   identities in your keychains: the name must start with
   `Developer ID Application:` (e.g. `"Developer ID Application: Guria
   Studio (ABCDE12345)"`); `Apple Development: you@example.com (...)` is the
   wrong kind. `sign-macos.sh` checks this right after importing the `.p12`
   and fails at once, listing the identities it found, instead of after a
   notary round trip.
2. **App Store Connect API key** for notarization: App Store Connect → Users
   and Access → Integrations → App Store Connect API → *Team Keys* → +, role
   *Developer*. Download the `.p8` (only once) and note its Key ID and the
   Issuer ID shown above the list.
3. **Repository secrets** (Settings → Secrets and variables → Actions), the
   same six `desktop.yml` uses for its signed builds on `main`:

   | Secret | Value |
   | --- | --- |
   | `MACOS_CERT_P12` | `base64 -i DeveloperID.p12` (the whole output, one line) |
   | `MACOS_CERT_PASSWORD` | the `.p12`'s export password |
   | `MACOS_SIGN_IDENTITY` | the certificate's name, e.g. `Developer ID Application: Guria Studio (ABCDE12345)` (`security find-identity -v -p codesigning`) |
   | `APPLE_API_KEY_P8` | `base64 -i AuthKey_XXXXXXXXXX.p8` |
   | `APPLE_API_KEY_ID` | the key's Key ID |
   | `APPLE_API_ISSUER` | the Issuer ID |

Nothing in the workflow changes: the next tag's DMG is signed, notarized and
stapled, named without `_UNSIGNED`, with its zip and `desktop.json`, and the
notes get no label. To replace an
unsigned DMG already published, run the workflow with `ref=<tag>` and
`publish` on, then delete the old asset (`gh release delete-asset <tag>
orch-desktop_<tag>_macos_universal_UNSIGNED.dmg`, and its `.sha256`) and the
labelled paragraph from the notes. Try it first with a dry run on a tag:
the signing steps run, nothing is published. If notarization does not
return *Accepted*, `sign-macos.sh` prints the submission id and the notary's
log (`xcrun notarytool log <id>`) in the job's output and fails, so reading
it needs no one's API key. Apple's notary unpacks the `.gz` files under
`Contents/Resources/server`, which is why the darwin orch builds there are
signed before they are gzipped (v0.34.0's submission was rejected for
exactly those, and for a certificate that was not a Developer ID one).

## Testing locally

```bash
goreleaser release --snapshot --clean
```

Builds every OS/arch pair and the archives under `dist/`, without
touching GitHub. `dist/` is
gitignored (the same `/dist/` rule the Python wheel build uses).

## `install.sh`

`scripts/install.sh` (also served at a stable URL for `curl | sh` once a
release exists) detects OS/arch, downloads the matching tarball from the
latest `v*` GitHub Release, and installs the binary to
`~/.local/bin` (or `$INSTALL_DIR` if set). See its own header comment for
the exact resolution order.

With no version it asks GitHub's releases API, which allows 60 requests an hour
without an account per public IP address; when that request fails the script
says so and suggests naming a version (`sh -s -- vX.Y.Z`), which only downloads
from `github.com/…/releases/download`.

It checks the tarball against the release's `checksums.txt` and **fails,
installing nothing**, when `checksums.txt` cannot be downloaded, does not
list the tarball, or lists a different hash. (Until this was tightened a
missing `checksums.txt` only printed a warning.) It uses `sha256sum`, or
`shasum -a 256` where that is all there is (older macOS).

`ORCH_VERIFY_ATTESTATION=1` adds `gh attestation verify` on the tarball, and
fails when `gh` is missing or the check does. It is off by default so the
one-liner keeps working without the GitHub CLI, and because releases cut
before provenance was added have no attestation to find. The
`smoke-install` job runs the installer with it on, so every release proves
its own attestation verifies.

`scripts/install_test.go` runs the script under `sh` against a fake GitHub
(a `curl` and a `uname` on `PATH` that serve fixture files), covering each
way a download can go unverified; it is part of `make test`.

## Verifying a release

Two independent checks, both against what the release workflow published:

```bash
# 1. Integrity: the archive is the one checksums.txt names.
sha256sum --ignore-missing -c checksums.txt
#    (no sha256sum, older macOS: compare `shasum -a 256 <file>` with its line)

# 2. Provenance: Guria-Studio/orch's release workflow built it, from a tag.
gh attestation verify orch_vX.Y.Z_linux_amd64.tar.gz --repo Guria-Studio/orch
```

The second needs the [GitHub CLI](https://cli.github.com), logged in, and a
release cut after provenance was added (the first `v*` tag after this
section was written). It also works on `checksums.txt` itself. To pin it to
the release workflow rather than any workflow in the repo, add
`--signer-workflow Guria-Studio/orch/.github/workflows/release-go.yml`.

## Pinned actions and Dependabot

Every `uses:` in `.github/workflows/` names a full commit SHA, with the
release it corresponds to as a `# vX.Y.Z` comment: a tag can be moved to
other code, a commit cannot. `.github/dependabot.yml` opens weekly PRs
against `develop` that move the SHA and the comment together (and for the
Go modules and both `pnpm` lockfiles), each waiting a week after a release
before proposing it. A new workflow pins its actions the same way: resolve
the tag with `gh api repos/<owner>/<repo>/git/ref/tags/<tag>` (and, for an
annotated tag, `gh api repos/<owner>/<repo>/git/tags/<sha>` for the commit).

## G7.2 — the clean-install smoke test

`release-go.yml`'s `smoke-install` job (`needs: goreleaser`) runs after
a real release publishes: on a bare `ubuntu-latest` runner with no Go
toolchain installed at all, it downloads that release's Linux amd64
tarball (the same way `install.sh` would), extracts it, and runs
`orch init` → `orch validate` → `orch doctor` against a scratch project —
proving the shipped binary actually works standalone, not just that it
compiled.
