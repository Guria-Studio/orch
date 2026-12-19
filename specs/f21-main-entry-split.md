---
type: spec
project_id: orch
phase: 21
version: 0.1
depends_on:
  - docs/prd/004-generative-ui.md
  - docs/arch/004-generative-ui.md
consumed_by:
  - orch-atomizer
generated_by: orch-spec
generated_at: 2026-12-19
title: Main entry split
---

# F21 — Main entry split

The desktop app's main entry is the script `dist/app/index.html` loads. NFR-5
of docs/prd/004-generative-ui.md bounds it: `scripts/chunk-budget.mjs` fails
CI when it grows more than 10 KB gzipped over `MAIN_BASELINE`.

By 089b91b8 the sidebar rows (F14), the footer (F15), canvas zoom (F18) and
file transfer (F19) had taken it to the edge: +9.7 KB. Every next UI pull
request went over. The baseline moved to 418_177 bytes in the pull request
that added this spec, so that work could land.

This phase gives the room back. It moves code a person does not need at the
first frame out of the main entry, into lazy chunks loaded the way the file
editor already is: `onceLoader` and `whenIdle` in `src/chunkLoad.ts`, plus
`lazy()`. It adds no dependency.

## F21.1 — Package: measure and split

### F21.1.T1 — Report the main entry by module, then move what is not first-frame into lazy chunks

**Part 1. The report.** Add `desktop/frontend/scripts/main-entry-report.mjs`.

- It runs Vite's `build()` API with the project's config (`vite.config.ts`)
  plus one inline plugin.
- In `generateBundle`, the plugin reads the entry chunk's `modules` and their
  `renderedLength`.
- It prints the 30 largest modules: path relative to `desktop/frontend`,
  rendered bytes, and share of the chunk.
- It also prints the entry's gzip -9 size, measured the same way
  `chunk-budget.mjs` measures it.
- Add `"report:entry": "node scripts/main-entry-report.mjs"` to
  `package.json`.
- No new dependency: Vite is already one.

**Part 2. Choose with the report.** Run the report and pick modules that the
first frame does not draw. The candidates to check, in this order:

- `GraphCanvas`, which `src/shell/Delivery.tsx` imports statically, while
  `src/shell/Tasks.tsx` already loads `TaskGraph` with `lazy()`;
- the canvas modules (`src/canvasView*.ts`, `src/shell/graph/`);
- the file-transfer flow behind a drop (`src/fileTransfer.ts`,
  `src/fileTransferReport.ts`, and the dialogs `src/shell/Files.tsx` opens);
- any large module the report shows that only a view behind a click uses.

Leave in the main entry what the first frame draws: the shell, the sidebar
rows and the footer. Moving them only makes them pop in.

**Part 3. Move them.**

- Each moved module loads through a `onceLoader` shared by its prefetch and
  its `lazy()`, as `src/shell/Files.tsx` does for `FileEditor`.
- The prefetch is held by `whenIdle` after startup, so the first use does not
  wait on the network.
- A `lazy()` whose load rejects swaps itself for a fresh one, as the
  existing ones do.
- `Suspense` fallbacks keep the layout: the same box, no spinner flash.

**Part 4. Lower the bar.** Run `pnpm build` and set `MAIN_BASELINE` in
`scripts/chunk-budget.mjs` to the new measured size, with a comment that
names this task and the modules moved. The main entry must end at least
10 KB gzipped under 418_177. Put the before/after report tables (top 10) in
the pull request description.

Done when:

- `pnpm report:entry` prints the table and the gzip size.
- `node scripts/chunk-budget.mjs` passes against the lowered `MAIN_BASELINE`.
- These tests pass:
  - The existing tests of each component whose import became lazy (for
    `Delivery` and `Files` among others) pass. Where a test rendered the
    component synchronously, it now awaits the lazy content with `findBy*`.
  - `desktop/frontend/src/chunkLoad.test.ts` gains a case: two calls to one
    `onceLoader`, made before and after `whenIdle` fires, run the load once.
- `pnpm typecheck` and `pnpm lint` pass.

- **Model**: claude/opus
- **Estimate**: 5h
- **Reason**: Choosing what leaves the first frame needs judgement across the app, and lazy boundaries must not regress loading states or tests. Premium tier.
- **Dependencies**: F17.2.T1, F19.3.T2, F20.1.T2
- **Files**:
  - `desktop/frontend/scripts/main-entry-report.mjs`
  - `desktop/frontend/scripts/chunk-budget.mjs`
  - `desktop/frontend/package.json`
  - `desktop/frontend/src/chunkLoad.ts`
  - `desktop/frontend/src/chunkLoad.test.ts`
  - `desktop/frontend/src/App.tsx`
  - `desktop/frontend/src/shell/Delivery.tsx`
  - `desktop/frontend/src/shell/Files.tsx`
  - `desktop/frontend/src/shell/graph/GraphCanvas.tsx`
