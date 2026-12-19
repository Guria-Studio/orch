// What the main entry is made of: builds the app with the project's config
// (vite.config.ts) plus one inline plugin that reads the entry chunk's modules
// in generateBundle, then prints the 30 largest by rendered length and the
// entry's gzip -9 size, measured as scripts/chunk-budget.mjs measures it (the
// built file dist/app/index.html loads, gzipped at level 9).
//
//   pnpm report:entry
//
// Rendered length is each module's minified-ish share of the chunk before the
// final minify pass, so the column adds up to about the raw chunk, not to the
// gzip figure; use it to rank, and the gzip line for the budget.
import { readFileSync } from "node:fs";
import { join, relative } from "node:path";
import { fileURLToPath } from "node:url";
import { gzipSync } from "node:zlib";
import { build } from "vite";

const root = fileURLToPath(new URL("..", import.meta.url));
const dist = join(root, "dist/app");
// REPORT_TOP=600 pnpm report:entry lists more (all of them, at that size).
const TOP = Number(process.env.REPORT_TOP) || 30;

let modules = null;
const report = {
  name: "main-entry-report",
  generateBundle(_, bundle) {
    const entry = Object.values(bundle).find((c) => c.type === "chunk" && c.isEntry);
    if (!entry) return;
    modules = Object.entries(entry.modules).map(([id, m]) => ({ id, bytes: m.renderedLength }));
  },
};

// As `vite build --mode production` from a plain shell: an inherited
// NODE_ENV (test, development) would pull React's development builds in.
process.env.NODE_ENV = "production";
await build({ root, configFile: join(root, "vite.config.ts"), mode: "production", logLevel: "warn", plugins: [report] });

if (!modules) {
  console.error("main-entry-report: the build had no entry chunk");
  process.exit(1);
}

// Module ids are absolute paths, sometimes with a \0 prefix or a ?query; show
// them relative to desktop/frontend (node_modules and ../../web stay readable).
const label = (id) => {
  const clean = id.replace(/^\0/, "").replace(/\?.*$/, "");
  return clean.startsWith("/") ? relative(root, clean) : clean;
};
const total = modules.reduce((n, m) => n + m.bytes, 0);
const rows = modules.sort((a, b) => b.bytes - a.bytes).slice(0, TOP);
const width = Math.max(...rows.map((r) => label(r.id).length), "module".length);
const pct = (n) => `${((n / total) * 100).toFixed(1)}%`;

console.log(`\n${"module".padEnd(width)}  ${"bytes".padStart(9)}  ${"share".padStart(6)}`);
for (const r of rows) console.log(`${label(r.id).padEnd(width)}  ${String(r.bytes).padStart(9)}  ${pct(r.bytes).padStart(6)}`);
console.log(`${"(all " + modules.length + " modules)".padEnd(width)}  ${String(total).padStart(9)}  100.0%`);

const html = readFileSync(join(dist, "index.html"), "utf8");
const entry = html.match(/<script[^>]*type="module"[^>]*src="\/?([^"]+\.js)"/)?.[1];
if (!entry) {
  console.error("main-entry-report: no module script in dist/app/index.html");
  process.exit(1);
}
const file = readFileSync(join(dist, entry));
const gz = gzipSync(file, { level: 9 }).length;
console.log(`\nmain entry ${entry}: ${file.length} B raw, ${gz} B gzip -9 (${(gz / 1024).toFixed(1)} KB)`);
