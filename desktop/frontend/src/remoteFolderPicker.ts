// Pure logic of the remote folder picker (C12, FR-22): joining a listed
// directory onto its parent, the breadcrumb trail, and what a typed path must
// look like before any bound call is made. The server stays the judge of
// whether a path exists; this only refuses what can never be a path.

export type Crumb = { name: string; path: string };

/** Joins a directory name from a listing onto the path it was listed under. */
export function joinPath(base: string, name: string): string {
  if (base === "" || base === "/") return `/${name}`;
  return `${base.replace(/\/+$/, "")}/${name}`;
}

/** The steps from the root to path: /home/me/src is home, me, src. */
export function breadcrumbs(path: string): Crumb[] {
  const out: Crumb[] = [];
  let at = "";
  for (const name of path.split("/").filter(Boolean)) {
    at = `${at}/${name}`;
    out.push({ name, path: at });
  }
  return out;
}

/** The folder above path, or "/" at the top. */
export function parentPath(path: string): string {
  const steps = breadcrumbs(path);
  return steps.length > 1 ? steps[steps.length - 2].path : "/";
}

export type TypedPath = { ok: true; path: string } | { ok: false; reason: "empty" | "relative" };

/** A typed path as one the server can be asked about: absolute, no trailing slash. */
export function validateTypedPath(raw: string): TypedPath {
  const p = raw.trim();
  if (!p) return { ok: false, reason: "empty" };
  if (!p.startsWith("/")) return { ok: false, reason: "relative" };
  const steps = breadcrumbs(p);
  return { ok: true, path: steps.length ? steps[steps.length - 1].path : "/" };
}
