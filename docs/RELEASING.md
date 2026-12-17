# Releasing `orch`

Two release lines share this repo's tag namespace, distinguished by tag
suffix rather than prefix (see the note on why, below).

| Tag shape | Builds | Workflow |
|---|---|---|
| `v*-py` | The archived Python wheel | `.github/workflows/release.yml` **on the `python-legacy` branch** |
| `v*` (no suffix) | The Go binary | `.github/workflows/release-go.yml` |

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
