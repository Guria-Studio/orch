/**
 * The prefix of a project's dashboard under `orch dashboard --portfolio`:
 * `/p/<id>`, and "" on a dashboard of one project and on the portfolio's own
 * page.
 *
 * One process serves every project there, each under its prefix, and the server
 * takes the prefix off before the project sees the request. So the page has to
 * put it on every address of the project it builds: the router does it for the
 * app's own links (its `basename`), API_BASE_URL for the API, and PROJECT_BASE
 * is for the few written by hand. What belongs to no project — the icon, the
 * built assets — stays at the root, where the portfolio serves it.
 *
 * The id is cut as the browser spells it, never decoded: it is a folder's name,
 * and "R&D" or "100%" would come back as another address.
 */
export function projectBase(pathname: string): string {
  return /^\/p\/[^/]+/.exec(pathname)?.[0] ?? ""
}

/** This page's prefix. Read once: going to another project loads the page again. */
export const PROJECT_BASE = typeof window === "undefined" ? "" : projectBase(window.location.pathname)

/**
 * The key this browser keeps the token under, for a dashboard served at base.
 * Every project of a portfolio is on one origin and has a token of its own:
 * with one key for all, opening a second project sent it the first one's, and
 * its 401 took that one away. With no base it is the key it always was.
 */
export function tokenKey(base: string): string {
  return `orch_token${base}`
}

/** This page's token. */
export const TOKEN_KEY = tokenKey(PROJECT_BASE)
