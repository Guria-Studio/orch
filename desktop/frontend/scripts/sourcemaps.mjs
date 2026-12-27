// The window's sourcemaps stay out of the app, which would grow with them, and
// are kept by the release to read the positions of an error report.
//
//   node scripts/sourcemaps.mjs move              after `vite build`
//   node scripts/sourcemaps.mjs <dir> <file:line:col>
import { copyFileSync, mkdirSync, readdirSync, readFileSync, rmSync } from "node:fs";
import { dirname, join, posix } from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";

// move takes every map of the build in dist to kept, and says how many.
export function move(dist, kept) {
  const maps = readdirSync(dist, { recursive: true }).filter((f) => f.endsWith(".map"));
  if (maps.length === 0) throw new Error(`no sourcemaps in ${dist}`);
  rmSync(kept, { recursive: true, force: true });
  for (const f of maps) {
    mkdirSync(dirname(join(kept, f)), { recursive: true });
    copyFileSync(join(dist, f), join(kept, f));
    rmSync(join(dist, f));
  }
  return maps.length;
}

const digits = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/";

// The numbers of one segment of a map's "mappings" (base64 VLQ).
function numbers(segment) {
  const out = [];
  let value = 0;
  let shift = 0;
  for (const c of segment) {
    const d = digits.indexOf(c);
    value += (d & 31) * 2 ** shift;
    if (d & 32) {
      shift += 5;
      continue;
    }
    out.push(value % 2 ? -Math.floor(value / 2) : value / 2);
    value = shift = 0;
  }
  return out;
}

// sourceAt turns a report's position, both counted from 1, into the source's.
export function sourceAt(kept, position) {
  const m = /^(assets\/[A-Za-z0-9_.-]+\.js):(\d+):(\d+)$/.exec(position);
  if (!m) throw new Error(`want assets/<name>.js:line:column, got ${position}`);
  const [file, line, col] = [m[1], Number(m[2]), Number(m[3])];
  const map = JSON.parse(readFileSync(join(kept, `${file}.map`), "utf8"));
  let source = 0;
  let sourceLine = 0;
  let sourceCol = 0;
  let found;
  const lines = map.mappings.split(";");
  for (let i = 0; i < Math.min(line, lines.length); i++) {
    let generated = 0;
    for (const segment of lines[i].split(",")) {
      const n = numbers(segment);
      if (n.length === 0) continue;
      generated += n[0];
      if (n.length < 4) continue;
      source += n[1];
      sourceLine += n[2];
      sourceCol += n[3];
      if (i === line - 1 && generated <= col - 1) found = [source, sourceLine, sourceCol];
    }
  }
  if (!found) throw new Error(`no source for ${position}`);
  // Sources are relative to the map's place in dist/app.
  const name = posix.join("dist/app", posix.dirname(file), map.sources[found[0]]);
  return `${name}:${found[1] + 1}:${found[2] + 1}`;
}

if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href) {
  const [first, position] = process.argv.slice(2);
  const frontend = join(dirname(fileURLToPath(import.meta.url)), "..");
  if (first === "move") {
    console.log(`${move(join(frontend, "dist/app"), join(frontend, "sourcemaps"))} sourcemaps moved to sourcemaps/`);
  } else if (first && position) {
    console.log(sourceAt(first, position));
  } else {
    console.error("usage: sourcemaps.mjs move | <sourcemaps dir> <assets/file.js:line:column>");
    process.exitCode = 2;
  }
}
