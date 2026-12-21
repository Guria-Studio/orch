# `internal/vcs/testdata/glab`

Real `glab` output, captured off the wire. Nothing here is hand-written — the
same rule as `../gh/README.md`, for the same reason: a parser fed shapes the CLI
never emits passes its tests and breaks on the first real run.

## `1.135.0/`

Captured on 2026-12-18 with `glab 1.135.0` for `vcs.ListOpenPRs` (F13.5.T2,
docs/arch/005-orca-style-sidebar.md D3): the open merge requests of a public
gitlab.com project, with fork and same-project rows. The version is in the path
because the field set is `glab`'s to change.

| file | what it is |
|---|---|
| `mr-list-open.json` | `GITLAB_HOST=gitlab.com glab mr list -R gitlab-org/cli --output json --per-page 8` — eight open merge requests, at least one from a fork (`source_project_id` ≠ `target_project_id`) and one from the project itself |

Regenerate with the same command and a newer `glab`, into a directory named
after its version; keep the old one while a test reads it. Nothing was redacted.
