import type { FooterActions } from "../StatusBar";
import type { Checkout } from "./checkout";

// The active folder's branch, marked "worktree" or "checkout"; the click
// shows Source Control. A placeholder for F16.4: draws nothing.
export function BranchItem({ branch, root, actions }: { branch: Checkout | null; root: string; actions: FooterActions }) {
  void branch;
  void root;
  void actions;
  return null;
}
