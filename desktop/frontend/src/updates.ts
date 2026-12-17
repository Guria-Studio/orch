import type { DesktopUpdate } from "./models";

// The new-release notice (updates.go): the Go side asks GitHub at most once a
// day and says whether a newer app is out; the page shows it in the status
// bar until the person dismisses that version. Only a release page on
// github.com is ever opened from it.

/** Where the dismissed version is kept (this window's storage). */
export const UPDATE_DISMISSED_KEY = "orch.desktopUpdate.dismissed";
/** How often the page asks again; the Go side's cache keeps GitHub to once a day. */
export const UPDATE_CHECK_MS = 6 * 60 * 60 * 1000;

/** The notice to show for a check's answer, or null: a newer app, not dismissed, with a github.com release page. */
export function updateNotice(u: DesktopUpdate | null | undefined, dismissed: string | null): { latest: string; url: string } | null {
  if (!u || u.off || !u.latest || !u.url) return null;
  if (dismissed === u.latest) return null;
  if (!u.url.startsWith("https://github.com/")) return null;
  return { latest: u.latest, url: u.url };
}
