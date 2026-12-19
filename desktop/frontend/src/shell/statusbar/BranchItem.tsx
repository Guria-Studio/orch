import { useT } from "../../i18n";
import { branchAriaLabel, branchItem, branchLabel } from "../../statusBarBranch";
import type { FooterActions } from "../StatusBar";
import type { Checkout } from "./checkout";

// The active folder's branch, marked "worktree" or "checkout": "feat/x ·
// worktree". A long name is cut with an ellipsis and whole in the tooltip; the
// click shows Source Control. Nothing for a folder that is not a repository.
export function BranchItem({ branch, root, actions }: { branch: Checkout | null; root: string; actions: FooterActions }) {
  useT(); // re-render on a language change
  const item = branchItem(branch);
  if (!item) return null;
  return (
    <button
      type="button"
      aria-label={branchAriaLabel(item)}
      title={branchLabel(item)}
      onClick={() => actions.showSourceControl(root)}
      className="shrink-0 rounded px-1 whitespace-nowrap hover:bg-white/[0.06] hover:text-fg"
    >
      {branchLabel(item, true)}
    </button>
  );
}
