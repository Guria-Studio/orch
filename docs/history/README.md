# orch — history

Everything under `docs/history/` is a record of how orch was planned and
built. None of it describes current behaviour: commands, flags, defaults and
plans here may be gone or different. For how orch works today, start at
[`docs/README.md`](../README.md).

| Path | What it is |
|---|---|
| [`brainstorm/`](brainstorm/) | Early brainstorms (vision and positioning, product checklist, next sprints) and the Go-rewrite notes (`go-migration-notes*`), which code comments still cite for why a behaviour differs from the Python line. Historical. |
| [`superpowers/`](superpowers/) | Sprint plans and design specs (F1–F4, G3–G5) written for the Python implementation. Historical. |
| [`design/`](design/) | Sprint design docs (SQLite backend, observability, preflight, dashboard profiles, tunnel manager) and issue proposals such as the #522 merge queue. Historical; a proposal here may never have shipped as written. |
| [`launch/`](launch/) | The Show HN plan that preceded the share-readiness plan: copy, the post draft, and the measurement script and its output. Historical. |
| [`presentations/`](presentations/) | A presentation page and its scope. Historical. |
| [`analysis/`](analysis/) | The code-review measurement (#521) that calibrated the Gemini reviewer. Historical. |
| [`brand/`](brand/) | A draft brand brief; `site/` follows its tokens. Historical. |
| [`README-dev.md`](README-dev.md) | The README of the Python implementation (≤ v0.11). Historical. |
| [`SQLITE-BACKEND.md`](SQLITE-BACKEND.md) | The SQLite backend as introduced in the Python line, when it was optional. Historical; SQLite is now the only runtime state. |
| [`agy_integration_guide.md`](agy_integration_guide.md) | The plan for adding the `agy` backend to the Python dispatcher. Historical. |
| `proposal.md`, `spec.md`, `design.md`, `tasks.md`, `verify-report.md`, `archive-report.md` | The original SDD artifacts from when orch was first built as a task orchestrator for a client monorepo (`my-app` here): intent, requirements, design, rollout, verify gaps and the delivery report. Historical, kept as provenance for early decisions (retry-once semantics, flock scope, strict-files revert, per-backend cost extraction). |
