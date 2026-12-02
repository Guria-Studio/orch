// What the browser tab may load. Only http, https and about:blank, plus the
// app's own file route (/_file/<token>/<file>) for a project's local pages.
// Search text is not sent anywhere. The Go side checks every URL it is handed
// again (browser.go); this is for answering before the round trip and for
// never putting a refused address in an iframe.

export type UrlResult = { ok: true; url: string } | { ok: false; reason: "empty" | "search" | "scheme" | "invalid"; hint: string };

const HINT = {
  empty: "Type an address: localhost:5173, example.com",
  search: "That is not an address. Type a host (localhost:5173, example.com) or a full http(s) URL; searching is not supported here.",
  scheme: "Only http, https and about:blank addresses open here.",
  invalid: "That address is not valid.",
} as const;

const refuse = (reason: keyof typeof HINT): UrlResult => ({ ok: false, reason, hint: HINT[reason] });

const KNOWN_SCHEME = /^(javascript|data|file|blob|about|mailto|tel|sms|wails|view-source|vbscript|chrome|ftp|ws|wss):/i;
const HTTP = /^https?:\/\//i;
const ANY_SCHEME_SLASHES = /^[a-z][a-z0-9+.-]*:\/\//i;
const HOST_PORT = /^[^\s/@]+:\d{1,5}([/?#]|$)/;
const ANY_SCHEME = /^[a-z][a-z0-9+.-]*:\S/i;
const BARE_HOST = /^(localhost|(\d{1,3}\.){3}\d{1,3}|\[[0-9a-f:]+\]|[a-z0-9-]+(\.[a-z0-9-]+)+)(:\d{1,5})?([/?#].*)?$/i;
const LOCAL = /^(localhost|[^/?#:]+\.localhost|(\d{1,3}\.){3}\d{1,3}|\[[0-9a-f:]+\])(:\d+)?([/?#].*)?$/i;

// What was typed as an address a tab may load, or why it cannot be one.
export function parseBrowserInput(text: string): UrlResult {
  const t = text.trim();
  if (!t) return refuse("empty");
  let candidate: string;
  if (t.toLowerCase() === "about:blank") return { ok: true, url: "about:blank" };
  if (HTTP.test(t)) candidate = t;
  else if (KNOWN_SCHEME.test(t) || ANY_SCHEME_SLASHES.test(t)) return refuse("scheme");
  else if (HOST_PORT.test(t)) candidate = `http://${t}`;
  else if (!/\s/.test(t) && ANY_SCHEME.test(t)) return refuse("scheme");
  else if (BARE_HOST.test(t)) candidate = `${LOCAL.test(t) ? "http" : "https"}://${t}`;
  else return refuse("search");
  try {
    const u = new URL(candidate);
    if ((u.protocol !== "http:" && u.protocol !== "https:") || !u.hostname || u.username || u.password) return refuse("invalid");
    return { ok: true, url: u.href };
  } catch {
    return refuse("invalid");
  }
}

// Whether a tab's url may be put in the iframe. appOrigin is the window's own
// origin (protocol + host); only its /_file/ route is allowed, never the app,
// its bindings or its API.
export function isAllowedURL(url: string, appOrigin = ""): boolean {
  if (url === "about:blank") return true;
  let u: URL;
  try {
    u = new URL(url);
  } catch {
    return false;
  }
  if (u.protocol === "http:" || u.protocol === "https:") return !!u.hostname && !u.username && !u.password;
  return !!appOrigin && `${u.protocol}//${u.host}` === appOrigin && u.pathname.startsWith("/_file/") && !u.username && !u.password;
}

// The address of a path the Go file route returned (Browser.FileURL).
export function fileRouteURL(appOrigin: string, path: string): string {
  if (!path.startsWith("/_file/") || path.startsWith("//")) throw new Error("not a file route path");
  return appOrigin + path;
}

// The window's own origin, as isAllowedURL wants it.
export const appOrigin = () => `${window.location.protocol}//${window.location.host}`;
