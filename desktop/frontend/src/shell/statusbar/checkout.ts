// What the footer's branch item reads: the active folder's branch and whether
// it is a linked worktree or the main checkout (Files.Checkout's answer).
// F16.4 fills it; until then it knows nothing, and the item draws nothing.
export type Checkout = { Branch: string; Repo: boolean; Worktree: boolean };

// `remote` is true for a folder on a server (its host answers, not this Mac).
export function useCheckout(root: string, remote: boolean, enabled: boolean, refreshKey: number): Checkout | null {
  void root;
  void remote;
  void enabled;
  void refreshKey;
  return null;
}
