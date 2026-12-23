import type { Workspace } from "./api";
import { hostOf } from "./hosts";
import { taskIdOfWorktree, type Opened } from "./worktrees";

// Which folders the window still knows, after the Go side's own rule
// (internal/workspace/local/admit.go): one the person added, or the worktree
// of a task of one. Pure.
export type KnownRoots = {
  workspaces: readonly Workspace[];
  opened: Opened;
  // Whether the list of this Mac's folders, and that of the servers', was
  // read: until then nothing is said to be gone.
  localRead: boolean;
  remoteRead: boolean;
};

/**
 * True for a folder orch does not serve (#980): no longer added, or still in
 * this Mac's saved list but not found when it was opened (its drive is not
 * connected); MissingFolder asks which. A folder on a server that is not
 * connected is still in the saved list, so it is not one.
 */
export function isMissing(root: string, k: KnownRoots): boolean {
  if (!root || !(hostOf(root) === "local" ? k.localRead : k.remoteRead)) return false;
  const project = k.opened.get(root)?.projectRoot;
  return !k.workspaces.some((w) => w.root === root || w.root === project || taskIdOfWorktree(root, w.root));
}
