import { useState, type ReactNode } from "react";
import { AlertTriangle } from "lucide-react";
import { branchFor, confirm, needsConfirm } from "../scmGuard";
import { useT } from "../i18n";

// Asks before the first Source Control write in a task worktree. `guard(action)`
// runs the action at once when nothing needs asking, else holds it behind the
// banner: Confirm records the root and runs it, Cancel drops it.
export function useWorktreeGuard(root: string): { guard: (action: () => void) => void; banner: ReactNode } {
  const [pending, setPending] = useState<{ root: string; action: () => void } | null>(null);
  const guard = (action: () => void) => {
    if (needsConfirm(root)) setPending({ root, action });
    else action();
  };
  const banner =
    pending && pending.root === root ? (
      <WorktreeWriteGuard
        root={root}
        onConfirm={() => {
          const { action } = pending;
          confirm(root);
          setPending(null);
          action();
        }}
        onCancel={() => setPending(null)}
      />
    ) : null;
  return { guard, banner };
}

export function WorktreeWriteGuard({ root, onConfirm, onCancel }: { root: string; onConfirm: () => void; onCancel: () => void }) {
  const t = useT();
  return (
    <div role="alert" className="flex shrink-0 items-center gap-2 border-b border-yellow-500/30 bg-yellow-500/10 px-3 py-1.5 text-xs text-yellow-200">
      <AlertTriangle className="size-3.5 shrink-0" />
      <span className="min-w-0 flex-1 select-text">{t("scm.worktree_guard", { branch: branchFor(root) })}</span>
      <button type="button" onClick={onConfirm} className="shrink-0 rounded-md border border-line-strong px-2 py-0.5 text-fg hover:bg-white/10">
        {t("scm.worktree_confirm")}
      </button>
      <button type="button" onClick={onCancel} className="shrink-0 rounded-md border border-line-strong px-2 py-0.5 text-fg hover:bg-white/10">
        {t("common.cancel")}
      </button>
    </div>
  );
}
