// The bundle budget of PRD 004 NFR-5 (docs/arch/004-generative-ui.md D7),
// run after `pnpm build` in CI (desktop.yml, desktop-test):
//
//   - the main entry (the script dist/app/index.html loads), gzipped, may grow
//     at most MAIN_GROWTH bytes over MAIN_BASELINE;
//   - the lazy chunk of the chat's components (shell/show/bodies.tsx, the
//     chunk Vite names bodies-*.js) must exist and stay under BODIES_MAX
//     gzipped.
//
// Sizes are gzip level 9 of the built file, the same way the baseline was
// measured. When the main entry grows on purpose, measure it again the same
// way and move the baseline in the PR that says why.
import { readFileSync, readdirSync } from "node:fs";
import { join } from "node:path";
import { fileURLToPath } from "node:url";
import { gzipSync } from "node:zlib";

// Measured on 8dcf4c35 (origin/develop, before F9) with `pnpm build`:
// assets/index-*.js, gzip -9. Moved from 397_732 in F13.3.T1: the sidebar model
// (F13.1 / F13.3, sidebarModel.ts + sidebarRows.ts) is now in the main entry and
// CI measured 398.6 KB, 10.2 KB over the old baseline (read off the CI log, so
// good to about 50 bytes; re-measure with `pnpm build` when it matters).
// Moved from 408_200 on 089b91b8 (origin/develop after F14.2–F14.5, F15.1,
// F18.2–F18.3 and F19.1 landed): those phases' rows, footer, canvas zoom and
// file transfer are in the main entry, measured 418_177 with `pnpm build`
// (+9.7 KB, at the edge, and every next UI pull request went over). Moving
// them out of the main entry is its own task (specs/f21-main-entry-split.md).
// Lowered from 418_177 in F21.1.T1, measured 387_419 with `pnpm build` (the
// entry was 423_363 before it, scripts/main-entry-report.mjs ranks what is in
// it): src/highlight.ts imported its language table from "shiki", which put
// shiki's whole runtime (@shikijs/core, vscode-textmate, primitive,
// engine-oniguruma, themes) in the main entry; it now imports "shiki/langs"
// and the runtime is a lazy chunk (loadShiki, prefetched when idle). Delivery's
// GraphCanvas and the canvas modules were already out (behind the lazy
// Quality view); the file-transfer flow is ~2 KB gzipped and stays.
const MAIN_BASELINE = 387_419;
const MAIN_GROWTH = 10 * 1024;
const BODIES_MAX = 200 * 1024;

const dist = fileURLToPath(new URL("../dist/app/", import.meta.url));
const gz = (file) => gzipSync(readFileSync(file), { level: 9 }).length;
const kb = (n) => `${(n / 1024).toFixed(1)} KB`;

const html = readFileSync(join(dist, "index.html"), "utf8");
const entry = html.match(/<script[^>]*type="module"[^>]*src="\/?([^"]+\.js)"/)?.[1];
if (!entry) {
  console.error("chunk-budget: no module script in dist/app/index.html; run pnpm build first");
  process.exit(1);
}
const bodies = readdirSync(join(dist, "assets")).filter((f) => /^bodies-.*\.js$/.test(f));

let failed = false;
const main = gz(join(dist, entry));
const growth = main - MAIN_BASELINE;
console.log(`main entry ${entry}: ${kb(main)} gzipped (baseline ${kb(MAIN_BASELINE)}, ${growth >= 0 ? "+" : ""}${kb(growth)}; budget +${kb(MAIN_GROWTH)})`);
if (growth > MAIN_GROWTH) {
  console.error(`chunk-budget: the main entry grew ${kb(growth)}, over the ${kb(MAIN_GROWTH)} allowed`);
  failed = true;
}
if (bodies.length !== 1) {
  console.error(`chunk-budget: expected one bodies-*.js chunk (shell/show/bodies.tsx behind React.lazy), found ${bodies.length}`);
  failed = true;
} else {
  const size = gz(join(dist, "assets", bodies[0]));
  console.log(`components chunk ${bodies[0]}: ${kb(size)} gzipped (max ${kb(BODIES_MAX)})`);
  if (size > BODIES_MAX) {
    console.error(`chunk-budget: the components chunk is ${kb(size)}, over ${kb(BODIES_MAX)}`);
    failed = true;
  }
}
process.exit(failed ? 1 : 0);
