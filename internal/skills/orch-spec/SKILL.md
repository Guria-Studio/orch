---
name: orch-spec
description: Use when an architecture under docs/arch/ needs to become dispatchable work for orch (step 3 of orch-plan). Writes specs/fN-<slug>.md in the exact markdown format orch atomize parses — phase, package and task headers with Model, Estimate, Reason, Dependencies and Files — one agent-sized task per header. Never edits tasks.json.
---

# orch-spec — architecture → atomizable spec

Third stage of **PRD → ARCH → SPEC → TASKS**. A spec is the one document that
is both read by a human and parsed by a program: `orch atomize` turns every
task header in it into a `tasks.json` entry, and when orch dispatches that task
the agent's prompt carries its title, its description, its `Files` as
*Files you may write*, and a *Spec ref (READ FIRST)* pointing back at this very
section. **Write each task as the complete brief for an agent that has read
nothing else.**

## Inputs

- The architecture: `docs/arch/NNN-<slug>.md`, especially *Work breakdown* and
  *Interfaces*. No architecture → run `orch-arch` first.
- The model routes: `.orchestrator/model_router.yaml`. Every `Model` you write
  should be one of its top-level keys, spelled exactly. A project scaffolded
  without a template starts with no routes; then use the `<backend>/<model>`
  form the router expects (`claude/sonnet`,
  `codex/gpt-5.6`, `opencode/...`) and `orch-tasks` adds the routes. A route
  with `task_size: small` takes small tasks only; one without the field takes
  normal ones.
- The existing task ids: `orch tasks` and every file already in `specs/`.
- The project id for the frontmatter: the first line of `orch explain`
  (`Project <id>`). A different `project_id` makes atomize warn on every run.

## Where it goes

`specs/f<N>-<slug>.md`, **one file per phase**. `specs/` is the project's
`spec_root` (from `.orchestrator/config.yaml`; check it if the project changed
it). `orch atomize` walks that directory and computes each task's `specRef` as
the file's path relative to it, so do not nest specs somewhere else.

## Format

The parser is line-based: **what does not match is not read**. `orch atomize`
warns about what looks like a header, a field or a path, but it cannot catch
everything, so follow this shape exactly.

```markdown
---
type: spec
project_id: sample-project
phase: 1
version: 0.1
depends_on:
  - docs/arch/001-auth.md
consumed_by:
  - orch-atomizer
generated_by: orch-spec
generated_at: 2026-09-13
title: Sign-in
---

# F1 — Sign-in

A user signs in with email and password and gets a session: milestone M1 of
docs/prd/001-auth.md, built as one vertical slice.

## F1.1 — Package: skeleton

### F1.1.T1 — Sign-in walking skeleton

Wire POST /session end to end before any real logic: the User and Session
types exactly as the Interfaces section of docs/arch/001-auth.md fixes them,
an in-memory user store seeded with one user, the route registered in the
router, and a handler that answers the JSON body the Interfaces section
describes. The password check is a plain comparison and the types have no
validation yet; F1.2 and F1.3 replace those stubs.

Done when: these tests pass in `src/api/session.test.ts` — the seeded user's
credentials answer 200 with a session; any other credentials answer 401.

Verify: `pnpm vitest run src/api/session.test.ts`. When it passes, finish; add no
more tests.

- **Model**: claude/sonnet
- **Estimate**: 3h
- **Reason**: Wiring across every layer; standard tier is enough.
- **Dependencies**:
- **Files**:
  - `src/auth/types.ts`
  - `src/auth/store.ts`
  - `src/api/router.ts`
  - `src/api/session.ts`
  - `src/api/session.test.ts`

## F1.2 — Package: domain

### F1.2.T1 — User and Session validation

Add validation to the User and Session types from F1.1.T1, as the Interfaces
section of docs/arch/001-auth.md states it. No persistence, no HTTP.

Done when: these tests pass in `src/auth/types.test.ts` — an empty email is
rejected; an expired session is rejected; a valid user and session are
accepted.

Verify: `pnpm vitest run src/auth/types.test.ts`. When it passes, finish; add no
more tests.

- **Model**: claude/sonnet
- **Estimate**: 2h
- **Reason**: Plain validation; standard tier is enough.
- **Dependencies**: F1.1.T1
- **Files**:
  - `src/auth/types.ts`
  - `src/auth/types.test.ts`

## F1.3 — Package: api

### F1.3.T1 — Password hashing and uniform 401

Replace the skeleton's plain comparison in POST /session with a password-hash
check. Wrong credentials answer 401 with no hint of which part was wrong.

Done when: these tests pass in `src/api/session.test.ts` — the right password
answers 200 with a session; a wrong password answers 401; an unknown email
answers 401 with the same body as a wrong password.

Verify: `pnpm vitest run src/api/session.test.ts`. When it passes, finish; add no
more tests.

- **Model**: claude/sonnet
- **Estimate**: 4h
- **Reason**: Auth logic with security edge cases.
- **Dependencies**: F1.1.T1
- **Files**:
  - `src/auth/password.ts`
  - `src/api/session.ts`
  - `src/api/session.test.ts`
```

### Headers

| Level | Syntax | Becomes |
| --- | --- | --- |
| Phase | `# F<n> — <title>` | `phase` of every task below it |
| Package | `## F<n>.<pkg> — <title>` | grouping only |
| Task | `### F<n>.<pkg>.T<n> — <title>` | one task, id `F<n>.<pkg>.T<n>` |

Integers without padding (`F1`, never `F01`). The separator may be `—`, `–`,
`-` or `:`; write `—`. A header that opens with one of these ids and cannot be
read (no separator, the wrong number of `#`) is a warning of `orch atomize`:
its task is left out, so fix it before `--apply`. So is a task with no title,
which is still created.

### Fields

Bullets under the task, labels in bold, English or Spanish
(`Model`/`Modelo`, `Estimate`/`Estimación`, `Reason`/`Razón`,
`Dependencies`/`Deps`, `Files`/`Archivos`). Any other label is warned about
and ignored — so a `Done when` line goes in the description, **not** as a
field.

- **Estimate** accepts `2h`, `1.5h`, `30m`, `2d` (a day is 8h). It is not
  decoration: orch derives the dispatch timeout from it
  (`estimateHours × default_timeout_multiplier`), so an estimate that is far
  too low gets the agent killed mid-task.
- **Dependencies**: task ids separated by `,` or `;`. Leave the value empty
  when there are none.
- **Files**: backticked paths as sub-bullets. They are the files the agent is
  told it may write, and what orch uses to keep concurrent tasks apart.

Everything between the task header and its first field bullet is the
**description**, multiline.

## Rules for good tasks

### Order of decision

1. Separate the work by behaviour, and look at how hard each part is.
2. Give design, integration and security, and the files that join the slice
   (shared types, router, registry, entry point), to a Claude or Codex route
   without `task_size`. Filling a stub in a file the skeleton left does not make
   that file shared.
   Pick the cheapest model that gets it right (`tier: premium` for design or
   security; a tier is a price, not a size) and say why in `Reason`.
3. Give the mechanical, well-defined work to a route with `task_size: small`,
   when `.orchestrator/model_router.yaml` has one. If it cannot be cut into
   pieces that each pass their own `Verify` within a small task's limits, give
   it whole to a route without `task_size`.
4. Size each task by its route: a small route takes small tasks, a route without
   the field takes normal ones. Never guess from the model's name, its price,
   its `tier` or whether its weights are open.
5. `orch-tasks` applies the spec and runs `orch validate`: split here each task
   it calls too big.

### Two layers

What every task needs, and what changes with its route. The numbers are a
starting point, not a law.

| | Every task | Small route | Any other route |
|---|---|---|---|
| Verification | one `Verify:` command in the description; with nothing to test, say so | the same | the same |
| End | when it passes, finish: no more tests | the same | the same |
| Signatures, paths, an example to imitate | present | complete | only what it cannot find itself |
| Of the spec, what the agent reads | its section first | only its section | more if it needs it |
| Files to write | exact paths | up to 3, tests included | no new limit |
| Reading in all | — | about 15,000 tokens | no new limit |
| Estimate | never empty | 0.5–1 h | 1–4 h, never above 8 h |

Normal tasks do not shrink to the small size: each one pays for its own start,
reading, check and merge.

A small task's agent gets its section of the spec and nothing else of it, so
keep the section under 8,000 characters (a longer one is not put in the prompt)
and make it hold everything: no "as above" and no rule that is only in the text
of the phase. Repeat it in the task.

A small task, for a route `pi/local-small` with `task_size: small`:

```markdown
# F3 — Prices

## F3.1 — Package: format

### F3.1.T1 — Format a price in cents

In `src/format/price.ts` export `formatPrice(cents: number, currency: string): string`.
Imitate `formatDate` in `src/format/date.ts`: same `Intl` use, same default locale.

Done when: these tests pass in `src/format/price.test.ts` — 1999 and "USD" give
"$19.99"; 0 gives "$0.00"; a negative amount keeps its sign.

Verify: `pnpm vitest run src/format/price.test.ts`. When it passes, finish; add no
more tests.

- **Model**: pi/local-small
- **Estimate**: 0.5h
- **Reason**: Mechanical, one function with an example beside it.
- **Dependencies**:
- **Files**:
  - `src/format/price.ts`
  - `src/format/price.test.ts`
```

### Every plan

- **A phase is a vertical slice; its first task is the skeleton.** The
  phase delivers one PRD milestone end to end. Its first task wires the
  thinnest path through every layer and owns the files the slice shares;
  the other tasks depend on it and fill in one layer each, in parallel, as
  F1.2.T1 and F1.3.T1 do above. Never a phase of only models or only
  endpoints.
- **One task = one agent session = one PR.** Split anything bigger than its
  route takes along the architecture's interfaces.
- **"Implement auth" is not a task.** Say what to build, which contract to
  honour (cite the architecture section) and a *Done when* an agent can check by
  running something.
- **Done when is a list of tests.** Name each behaviour that proves the task —
  one test per behaviour, edge cases included — and the test file they go in,
  and list that file under **Files**. With `dispatch.tdd` on, the agent writes
  them first (the `orch-tdd` skill) and the local verify sends back a change
  that touches no test file, unless it is documentation alone. A task with
  nothing to test (docs, config) says so instead.
- **Dependencies are real, and only real.** A task depends on another only if
  it needs that task's output to start. Missing ones make orch run tasks in
  the wrong order; spurious ones serialise work that could run in parallel.
  `orch validate` rejects unknown ids and cycles.
- **Two tasks that can run at the same time never share a file.** If they
  must, make one depend on the other.
- **Never renumber a task that has been atomized.** `orch atomize` merges by
  id: a renumbered task becomes a new task *plus* an orphan of the old one,
  with its status and history left behind. Append new ids instead
  (`F1.1.T4`), even out of order.
- **Nothing field-like inside code fences.** The parser skips ``` fences (not
  `~~~`) entirely — a task written inside one is not imported.


## End-to-end tests for a phase with screens

A phase that ships something a person clicks through ends with **one E2E
task**, in its own package, depending on the tasks that build those screens.
Its agent brings the app up, explores it in a browser and leaves Playwright
specs (the `orch-e2e` skill); orch's local verify then runs those specs on
every later task (with `verify.e2e_smoke`, when a phase closes, and the
`@smoke` ones when a package does).

```markdown
## F2.9 — Package: e2e

### F2.9.T1 — E2E: checkout flows

Cover the checkout flows docs/prd/002-checkout.md promises, in a real browser
against the running app, following the orch-e2e skill.

Done when: these tests pass in `tests/e2e/checkout.spec.ts` — a cart shows
its items and total; paying with a valid card shows the receipt; a declined
card shows the decline and keeps the cart.

Verify: `pnpm playwright test tests/e2e/checkout.spec.ts`. When it passes, finish; add no
more tests.

- **Model**: claude/sonnet
- **Estimate**: 3h
- **Reason**: Browser exploration and flaky-free specs need a capable model.
- **Dependencies**: F2.2.T1, F2.3.T1
- **Files**:
  - `tests/e2e/checkout.spec.ts`
  - `playwright.config.ts`
```

One E2E task per phase, not per screen, because the flows cross screens; a phase
with no UI gets none (its integration tests are its tasks' own).

## Closing tasks

Only when `.orchestrator/model_router.yaml` has a route with `task_size: small`,
or `.orchestrator/config.yaml` has a `verify.e2e_smoke` command; with neither,
plan as if this section were not here.

End every package with a closing task: it depends, directly or through others,
on every other task of its package. The last one of a phase depends on every
other task of the phase too. In a phase with screens that is the E2E task above.
Give it a Claude Sonnet or Codex route without `task_size`, also when it is the
only task of its package.

Its description, which is all its agent gets, says to put the package's pieces
together, to write an integration test of its own, to review the package's
changes, to end its done note with a line starting `Verdict:` and to block its
task when it would not accept them.

Only with `verify.e2e_smoke` does it write smoke tests too, and `orch validate`
check its dependencies and route.

## Check before handing off

```bash
orch atomize --file specs/f1-<slug>.md --list    # what the parser sees
```

Compare the listed ids with the tasks you meant to write, and read every
warning — each one is a line the parser dropped or misread. Fix and re-run
until the list is exactly your tasks and there are no warnings. Then hand off
to `orch-tasks`; do not run `--apply` from this skill.
