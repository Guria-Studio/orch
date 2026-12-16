import { hostTone, type HostTone, type ServerInfo } from "./servers";

// The "Add project" menu's logic (shell/AddProject.tsx): where a project is
// added (this Mac or a saved server), remembered for next time, and the
// client-side checks of the clone and create dialogs. The checks mirror the
// Go side's (internal/workspace/local/repos.go: checkCloneURL, CloneName,
// checkRepoName) so a typo is said under its field at once; the Go side's
// answer stays the authority, and a refusal it gives is shown the same way.

/** "" is this Mac; anything else a saved server's id. */
export type Target = string;

export type AddAction = "browse" | "clone" | "create";
export type AddChoice = { action: AddAction; target: Target };

const enc = new TextEncoder();
const bytes = (s: string) => enc.encode(s).length;

// maxCloneURL and maxRepoName in repos.go, in bytes.
const MAX_CLONE_URL = 2048;
const MAX_REPO_NAME = 255;

// cloneHost, cloneUser and scpLike in repos.go.
const CLONE_HOST = /^[A-Za-z0-9][A-Za-z0-9.-]*$/;
const CLONE_USER = /^[A-Za-z0-9_][A-Za-z0-9._-]*$/;
const SCP_LIKE = /^(?:([^@/:]+)@)?([^@/:]+):(.+)$/;

// The transports a clone may use from the page: https and ssh (scp-like is ssh).
const PROTOCOLS = ["https", "ssh"];

const badChar = (r: number) => r <= 0x20 || r === 0x7f || r === 0x5c || (r >= 0x80 && r <= 0x9f);

/** A URL's parts as Go's url.Parse splits one with "://"; null where Go's would fail. */
type Parsed = { scheme: string; user: string | null; password: boolean; host: string; port: string; path: string; query: boolean; fragment: string };

function parseURL(raw: string): Parsed | null {
  const i = raw.indexOf("://");
  if (i < 0) return null;
  const scheme = raw.slice(0, i);
  let rest = raw.slice(i + 3);
  let fragment = "";
  const hash = rest.indexOf("#");
  if (hash >= 0) {
    fragment = rest.slice(hash + 1);
    rest = rest.slice(0, hash);
  }
  // A "?" (even a trailing one, Go's ForceQuery) is a query.
  const q = rest.indexOf("?");
  const query = q >= 0;
  if (query) rest = rest.slice(0, q);
  const slash = rest.indexOf("/");
  const authority = slash < 0 ? rest : rest.slice(0, slash);
  const rawPath = slash < 0 ? "" : rest.slice(slash);
  const at = authority.lastIndexOf("@");
  let user: string | null = null;
  let password = false;
  if (at >= 0) {
    const info = authority.slice(0, at);
    const colon = info.indexOf(":");
    password = colon >= 0;
    user = colon >= 0 ? info.slice(0, colon) : info;
  }
  const hostport = authority.slice(at + 1);
  let host = hostport;
  let port = "";
  const colon = hostport.lastIndexOf(":");
  if (colon >= 0) {
    host = hostport.slice(0, colon);
    port = hostport.slice(colon + 1);
    if (!/^[0-9]*$/.test(port)) return null; // Go: invalid port
  }
  let path: string;
  try {
    path = decodeURIComponent(rawPath);
  } catch {
    return null; // Go: invalid URL escape
  }
  return { scheme, user, password, host, port, path, query, fragment };
}

/**
 * Whether raw is a git URL a clone accepts: https://host[:port]/path,
 * ssh://[user@]host[:port]/path or [user@]host:path. Refused as the Go side
 * refuses: a leading "-", any "::" (ext::, fd::), http://, git://, file:// and
 * local paths, a password, spaces, control characters and backslashes, a
 * query or a fragment.
 */
export function validCloneURL(raw: string): boolean {
  if (raw === "" || bytes(raw) > MAX_CLONE_URL || raw.startsWith("-") || raw.includes("::")) return false;
  for (const ch of raw) if (badChar(ch.codePointAt(0)!)) return false;
  if (!raw.includes("://")) {
    const m = SCP_LIKE.exec(raw);
    if (!m || !PROTOCOLS.includes("ssh")) return false;
    if (m[1] !== undefined && !CLONE_USER.test(m[1])) return false;
    return CLONE_HOST.test(m[2]) && !m[3].startsWith("-");
  }
  const u = parseURL(raw);
  if (!u || !PROTOCOLS.includes(u.scheme) || u.query || u.fragment !== "") return false;
  if (!CLONE_HOST.test(u.host) || u.path === "" || u.path === "/") return false;
  if (u.port !== "") {
    const n = Number(u.port);
    if (!Number.isInteger(n) || n < 1 || n > 65535) return false;
  }
  if (u.user !== null && (u.password || !CLONE_USER.test(u.user))) return false;
  return true;
}

/**
 * Whether name is a folder name the Go side creates: one path element of 1 to
 * 255 bytes, not starting with "." or "-", without surrounding spaces, and
 * with no "/", "\", ":" or control character.
 */
export function validRepoName(name: string): boolean {
  if (name === "" || bytes(name) > MAX_REPO_NAME || name.startsWith(".") || name.startsWith("-") || name.trim() !== name) return false;
  for (const ch of name) {
    const r = ch.codePointAt(0)!;
    if (r < 0x20 || r === 0x7f || ch === "/" || ch === "\\" || ch === ":" || (r >= 0x80 && r <= 0x9f)) return false;
  }
  return true;
}

/**
 * The folder name a clone of raw gets when none is typed, as Go's CloneName:
 * the last element of its path without ".git" (git@host:o/app.git is app), or
 * "" when that is not a valid name.
 */
export function cloneName(raw: string): string {
  let p = raw;
  const i = raw.indexOf("://");
  if (i >= 0) {
    const u = parseURL(raw);
    p = u ? u.path : raw.slice(i + 3);
  } else {
    const m = SCP_LIKE.exec(raw);
    if (m) p = m[3];
  }
  p = p.replace(/\/+$/, "");
  const slash = p.lastIndexOf("/");
  if (slash >= 0) p = p.slice(slash + 1);
  if (p.endsWith(".git")) p = p.slice(0, -4);
  return validRepoName(p) ? p : "";
}

/** Whether a typed parent folder is one the Go side can take: an absolute path. */
export const validParent = (path: string): boolean => path.startsWith("/");

// ---- the target, remembered ----

/** What the window's storage needs to offer; tests pass a Map-backed one. */
export type KeyStore = Pick<Storage, "getItem" | "setItem">;

const TARGET_KEY = "orch.addProject.target";
const parentKey = (target: Target) => `orch.addProject.parent.${target || "local"}`;

function store(): KeyStore | null {
  try {
    return typeof localStorage === "undefined" ? null : localStorage;
  } catch {
    return null;
  }
}

function read(key: string, s: KeyStore | null): string {
  try {
    return s?.getItem(key) ?? "";
  } catch {
    return "";
  }
}

function write(key: string, value: string, s: KeyStore | null) {
  try {
    s?.setItem(key, value);
  } catch {
    // storage blocked: the choice lasts until the window closes
  }
}

/** The target saved last time, as saved ("" when none). */
export const savedTarget = (s: KeyStore | null = store()): Target => read(TARGET_KEY, s);
export const saveTarget = (target: Target, s: KeyStore | null = store()) => write(TARGET_KEY, target, s);

/** The parent folder last used on target, "" when none. */
export const savedParent = (target: Target, s: KeyStore | null = store()): string => read(parentKey(target), s);
export const saveParent = (target: Target, parent: string, s: KeyStore | null = store()) => write(parentKey(target), parent, s);

/** The target in use: the saved one while that server is still saved, else this Mac. */
export function resolveTarget(saved: Target, servers: readonly ServerInfo[]): Target {
  return saved && servers.some((s) => s.id === saved) ? saved : "";
}

/** How a target stands: this Mac is always ready; a server is its status dot. */
export type TargetTone = "local" | HostTone;

export function targetTone(target: Target, servers: readonly ServerInfo[]): TargetTone {
  if (!target) return "local";
  return hostTone(servers.find((s) => s.id === target)?.state);
}

/** The parent a dialog starts with: the one used last on target, else a server's home. */
export function defaultParent(target: Target, servers: readonly ServerInfo[], s: KeyStore | null = store()): string {
  return savedParent(target, s) || (target ? (servers.find((x) => x.id === target)?.home ?? "") : "");
}
