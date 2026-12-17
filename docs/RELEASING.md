# Releasing `orch`

Two release lines share this repo's tag namespace, distinguished by tag
suffix rather than prefix (see the note on why, below).

| Tag shape | Builds | Workflow |
|---|---|---|
| `v*-py` | The archived Python wheel | `.github/workflows/release.yml` **on the `python-legacy` branch** |
| `v*` (no suffix) | The Go binary | `.github/workflows/release-go.yml` |
| `v*` (no suffix) | The macOS desktop app's DMG, attached to the same release | `.github/workflows/release-desktop.yml` |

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

## Desktop app (macOS)

The same `v*` tag push also runs `.github/workflows/release-desktop.yml`,
which builds `desktop/` on a macOS runner and attaches its DMG to the release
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
   tag's build). Then makes the DMG and signs, notarizes and staples it too
   (`desktop/scripts/sign-macos.sh --dmg`).
4. Waits for the tag's GitHub release (goreleaser makes it with
   `GITHUB_TOKEN`, which fires no `release` event, so the workflow listens to
   the tag push itself and polls for up to 30 minutes), then uploads
   `orch-desktop_<tag>_macos_universal.dmg` and its `.sha256`.

**Until the secrets exist** the DMG is published anyway, ad-hoc signed and
named `orch-desktop_<tag>_macos_universal_UNSIGNED.dmg`, and a paragraph is
appended to the release notes (marked `<!-- orch:desktop-unsigned -->`, no
list item, so the notes' highlights stay the PRs') telling users that macOS
blocks it on first open and how to open it anyway.

The app reads these releases for its new-release notice (a DMG named for
that tag, signed or not, makes a release count; `internal/update`
`DesktopReleases`).

### Dry run

Actions → *Release desktop app* → *Run workflow*. With `publish` off (the
default) it packages from the branch it runs on (or `ref`), runs every check
and leaves the DMG as the run's artifact (`orch-desktop-dmg`, 14 days);
nothing is uploaded to a release and, for a branch, no secret is read. With
`ref` set to an existing tag and `publish` on, it (re)attaches that tag's DMG,
replacing an asset of the same name. `gh workflow run release-desktop.yml -f
ref=v0.31.0` is the same from a terminal.

### Turning on signing and notarization

Needs a paid Apple Developer Program membership (USD 99 a year; an
individual or an organization account; the Account Holder creates the
certificate). Then, once:

1. **Developer ID Application certificate.** In Xcode (Settings → Accounts →
   Manage Certificates → + → *Developer ID Application*) or at
   developer.apple.com → Certificates → + → *Developer ID Application*
   (with a CSR from Keychain Access). Export it **with its private key**
   from Keychain Access as a `.p12` with a password. Not "Apple
   Development", not "Mac App Distribution": those do not pass Gatekeeper
   outside the App Store.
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
stapled, named without `_UNSIGNED`, and the notes get no label. To replace an
unsigned DMG already published, run the workflow with `ref=<tag>` and
`publish` on, then delete the old asset (`gh release delete-asset <tag>
orch-desktop_<tag>_macos_universal_UNSIGNED.dmg`, and its `.sha256`) and the
labelled paragraph from the notes. Try it first with a dry run on a tag:
the signing steps run, nothing is published. If notarization rejects the
bundle, read the log with `xcrun notarytool log <submission id>` (the
bundled orch builds under `Contents/Resources/server` are gzipped data, not
signed code; if the notary service objects to them, they need signing with
the same identity before they are gzipped).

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

## G7.2 — the clean-install smoke test

`release-go.yml`'s `smoke-install` job (`needs: goreleaser`) runs after
a real release publishes: on a bare `ubuntu-latest` runner with no Go
toolchain installed at all, it downloads that release's Linux amd64
tarball (the same way `install.sh` would), extracts it, and runs
`orch init` → `orch validate` → `orch doctor` against a scratch project —
proving the shipped binary actually works standalone, not just that it
compiled.
