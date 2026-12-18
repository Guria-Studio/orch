import type { Workspace } from "./api";
import type { Conversation } from "./chat";
import type { Overviews } from "./sidebarSnapshot";

// docs/arch/005-orca-style-sidebar.md C9. Signature from F12.1; F12.4 fills the body.
export type ProjectHits = { self: boolean; conversations: Set<string>; worktrees: Set<string> /* worktree roots */ };
export type SearchHits = Map<string /* project root */, ProjectHits>;

export function sidebarMatches(_query: string, _workspaces: Workspace[], _conversations: Conversation[], _overviews: Overviews): SearchHits | null {
  return null;
}
