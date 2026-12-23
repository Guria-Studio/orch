// The file tree's context menu: what it offers for a row (or the background)
// and the checks on a typed name. Pure, so it is tested without a window.
import type { ImportResult } from "../models";
import { t } from "../i18n";
import { parseRoot } from "../hosts";

export type OpenApp = { id: string; label: string };
export type Caps = { reveal: boolean; trash: boolean; apps: OpenApp[] };

// The row right-clicked; null is the tree's background, i.e. the project's root.
export type Target = { path: string; dir: boolean } | null;

export type MenuItem =
  | { kind: "sep" }
  | {
      kind: "item";
      id: string;
      label: string;
      danger?: boolean;
      submenu?: MenuItem[];
      // Shown but not usable; `hint` says why (a remote file's Reveal / Open With).
      disabled?: boolean;
      hint?: string;
      // Asked before the action runs (a remote file's trash names the server's).
      confirm?: { title: string; body: string; action: string };
    };

// The server a remote root lives on; null for a local root.
export type RemoteScope = { server: string } | null;

// The menu's scope for root: null for a folder on this Mac; for a server's,
// its name (serverName, "" for the id) and Move to Trash, whatever this Mac
// has. Every server connected runs this app's build, so it serves its trash.
export function menuScope(root: string, caps: Caps, serverName = ""): { caps: Caps; remote: RemoteScope } {
  const { host } = parseRoot(root);
  if (host === "local") return { caps, remote: null };
  return { caps: { ...caps, trash: true }, remote: { server: serverName || host } };
}

// What is asked before path goes to server's trash (FR-52).
export const trashConfirm = (path: string, server: string) => ({
  title: t("remote.menu.trash_confirm.title", { name: baseOf(path), server }),
  body: t("remote.menu.trash_confirm.body", { server }),
  action: t("remote.menu.trash_confirm.action", { server }),
});

const sep: MenuItem = { kind: "sep" };
const item = (id: string, label: string, extra: Partial<MenuItem> = {}): MenuItem => ({ kind: "item", id, label, ...extra }) as MenuItem;

// The files the browser tab can show from the project: pages and images (the
// types desktop/browser.go's file route serves for them). A PDF is left out:
// a sandboxed frame may not show it.
const BROWSABLE = /\.(html|htm|svg|png|jpe?g|gif|webp)$/i;
export const isBrowsable = (path: string) => BROWSABLE.test(path);

// Groups of entries, in order, with a separator between the groups that are
// not empty. A first or last separator never shows.
export function buildMenu(target: Target, caps: Caps, canPaste: boolean, remote: RemoteScope = null): MenuItem[] {
  const groups: MenuItem[][] = [[item("new-file", t("files.menu.new_file")), item("new-dir", t("files.menu.new_folder"))]];
  if (target) {
    groups.push([
      item("copy", t("files.menu.copy")),
      ...(canPaste ? [item("paste", t("files.menu.paste"))] : []),
      item("copy-path", t("files.menu.copy_path")),
      item("copy-rel", t("files.menu.copy_rel_path")),
      item("duplicate", t("files.menu.duplicate")),
      ...(target.dir ? [] : [item("view", t("files.menu.view"))]),
      // The browser tab serves files of this Mac's folders only (Browser.FileURL).
      ...(!target.dir && isBrowsable(target.path)
        ? [remote ? item("browser", t("files.menu.browser"), { disabled: true, hint: t("remote.menu.browser_local_only", { server: remote.server }) }) : item("browser", t("files.menu.browser"))]
        : []),
    ]);
  } else if (canPaste) {
    groups[0].push(item("paste", t("files.menu.paste")));
  }
  const where: MenuItem[] = [];
  if (remote) {
    // Finder and the apps on this Mac cannot reach a file on a server: say so
    // instead of leaving the entries out.
    const server = remote.server;
    if (target) where.push(item("open-in", t("files.menu.open_in"), { disabled: true, hint: t("remote.menu.open_with_local_only", { server }) }));
    where.push(item("reveal", t("files.menu.reveal"), { disabled: true, hint: t("remote.menu.reveal_local_only", { server }) }));
  } else {
    if (target && caps.apps.length) where.push(item("open-in", t("files.menu.open_in"), { submenu: caps.apps.map((a) => item(`open:${a.id}`, a.id === "default" ? t("files.menu.default_app") : a.label)) }));
    if (caps.reveal) where.push(item("reveal", t("files.menu.reveal")));
  }
  groups.push(where);
  if (target) {
    const trash = item("trash", t("files.menu.trash"), { danger: true, ...(remote && { confirm: trashConfirm(target.path, remote.server) }) });
    groups.push([item("rename", t("files.menu.rename")), ...(caps.trash ? [trash] : [])]);
  }
  return groups
    .filter((g) => g.length)
    .flatMap((g, i) => (i ? [sep, ...g] : g));
}

// Why a typed name cannot be used, or "" when it can. The Go side checks it
// again; this is for answering before the round trip.
export function nameProblem(name: string, siblings: string[] = [], current = ""): string {
  const n = name.trim();
  if (!n) return t("files.name.empty");
  if (n === "." || n === "..") return t("files.name.invalid", { name: n });
  if (/[\\/\0]/.test(n)) return t("files.name.slash");
  if (n !== current && siblings.includes(n)) return t("files.name.exists", { name: n });
  return "";
}

export const dirOf = (path: string) => (path.includes("/") ? path.slice(0, path.lastIndexOf("/")) : "");
export const baseOf = (path: string) => path.slice(path.lastIndexOf("/") + 1);
export const absPath = (root: string, rel: string) => (rel ? `${root.replace(/\/$/, "")}/${rel}` : root);

// A line saying what a drop from the Finder did: how many copied, what was
// renamed or left out or failed.
export function importSummary(res: ImportResult): { text: string; error: boolean } {
  const items = res.items ?? [];
  const failed = items.filter((i) => i.error);
  const done = items.length - failed.length;
  const parts: string[] = [];
  if (done) parts.push(t("files.import.copied", { count: done }));
  const renamed = items.filter((i) => i.renamed).map((i) => i.dest);
  if (renamed.length) parts.push(t("files.import.renamed", { names: renamed.join(", ") }));
  const skipped = items.reduce((n, i) => n + (i.skipped?.length ?? 0), 0);
  if (skipped) parts.push(t("files.import.skipped", { count: skipped }));
  if (failed.length) parts.push(t("files.import.failed", { count: failed.length, errors: failed.map((i) => i.error).join("; ") }));
  return { text: parts.join(". ") || t("files.import.nothing"), error: failed.length > 0 };
}
