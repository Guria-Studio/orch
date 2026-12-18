import type { Workspace } from "./api";
import type { Conversation } from "./chat";
import { t as tr } from "./i18n";
import type { Overviews } from "./sidebarSnapshot";

// docs/arch/005-orca-style-sidebar.md C9, decision D13.
export type ProjectHits = { self: boolean; conversations: Set<string>; worktrees: Set<string> /* worktree roots */ };
export type SearchHits = Map<string /* project root */, ProjectHits>;

/**
 * What a sidebar search matches, per project or folder root (local and remote
 * alike): its name, its conversations' titles (the untitled fallback
 * included) and its worktrees' branch or task id. Case-insensitive substring.
 * null for an empty or blank query (nothing is filtered); a root with no
 * match has no entry.
 */
export function sidebarMatches(query: string, workspaces: Workspace[], conversations: Conversation[], overviews: Overviews): SearchHits | null {
  const q = query.trim().toLowerCase();
  if (!q) return null;
  const has = (s: string) => s.toLowerCase().includes(q);
  const hits: SearchHits = new Map();
  for (const w of workspaces) {
    const entry: ProjectHits = { self: has(w.name), conversations: new Set(), worktrees: new Set() };
    for (const c of conversations) {
      if (c.projectId === w.root && has(c.title || tr("shell.tab.new_conversation"))) entry.conversations.add(c.id);
    }
    for (const wt of overviews.byRoot.get(w.root)?.worktrees ?? []) {
      if (has(wt.branch) || has(wt.taskId)) entry.worktrees.add(wt.root);
    }
    if (entry.self || entry.conversations.size > 0 || entry.worktrees.size > 0) hits.set(w.root, entry);
  }
  return hits;
}
