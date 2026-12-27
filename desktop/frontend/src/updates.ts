import type { UpdateStatus } from "./models";

/** What the notice reads of an UpdateStatus. */
export type ReleaseFacts = Pick<UpdateStatus, "off" | "latest" | "url"> & { current?: string };

// The new-release notice (updates.go, updateservice.go): the Go side asks
// GitHub about once a day and keeps the answer; the page shows a newer app in the status bar
// until the person dismisses that version. Only a release page on
// github.com is ever opened from it.

/** Where the dismissed version is kept (this window's storage). */
export const UPDATE_DISMISSED_KEY = "orch.desktopUpdate.dismissed";
/** The version whose "was updated to" notice was dismissed. */
export const UPDATE_TOLD_KEY = "orch.desktopUpdate.told";
/** How often the page reads the Go side's answer, which costs no request. */
export const UPDATE_CHECK_MS = 60 * 1000;

/** The notice to show for a check's answer, or null: a newer app, not dismissed, with a github.com release page. */
export function updateNotice(u: ReleaseFacts | null | undefined, dismissed: string | null): { latest: string; url: string } | null {
  if (!u || u.off || !u.latest || !u.url) return null;
  if (dismissed === u.latest) return null;
  if (!u.url.startsWith("https://github.com/")) return null;
  return { latest: u.latest, url: u.url };
}
