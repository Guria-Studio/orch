import { t } from "./i18n";
import type { Checkout } from "./shell/statusbar/checkout";

// What the footer says about the active folder's branch (Files.Checkout): the
// branch (a detached HEAD's short hash as given) and whether the folder is a
// linked worktree or the main checkout.
export type BranchItemData = { branch: string; worktree: boolean };

// The longest branch the footer draws before cutting it with an ellipsis; the
// full name stays in the tooltip and the accessible name.
export const BRANCH_MAX = 28;

// Nothing when there is no answer or the folder is not a repository.
export function branchItem(checkout: Checkout | null | undefined): BranchItemData | null {
  if (!checkout || !checkout.repo) return null;
  return { branch: checkout.branch, worktree: checkout.worktree };
}

const kindOf = (item: BranchItemData): string => t(item.worktree ? "statusbar.branch.worktree" : "statusbar.branch.checkout");

export function shortBranch(branch: string, max = BRANCH_MAX): string {
  const chars = Array.from(branch);
  return chars.length <= max ? branch : `${chars.slice(0, max - 1).join("")}…`;
}

// "feat/x · worktree", "main · checkout"; the branch is cut when `short`.
export function branchLabel(item: BranchItemData, short = false): string {
  return `${short ? shortBranch(item.branch) : item.branch} · ${kindOf(item)}`;
}

// The accessible name: the whole branch and its kind, then what a click does.
export function branchAriaLabel(item: BranchItemData): string {
  return t("statusbar.branch.label", { branch: item.branch, kind: kindOf(item) });
}
