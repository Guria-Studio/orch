import { useCallback, useEffect, useRef, useState } from "react";
import { ChevronDown, ChevronRight } from "lucide-react";
import { Files } from "../../bindings/github.com/Guria-Studio/orch/desktop";
import type { FolderOverview, TaskWorktree } from "../models";
import type { ProjectHits } from "../sidebarSearch";
import { errorText } from "../coded";
import { useT } from "../i18n";
import type { ServerInfo } from "../servers";
import { onGone, worktreeHostLabel, worktreeOpenRoot } from "../worktrees";

export type WorktreeList = { list: TaskWorktree[] | null; truncated: boolean; error: string; refresh: () => void };

/**
 * A project's task worktrees from Files.Worktrees, kept fresh: read once on
 * mount (when `enabled`), again when the window regains focus and when a
 * worktree is reported gone. The latest read wins.
 */
export function useWorktrees(root: string, enabled = true): WorktreeList {
  const [state, setState] = useState<{ list: TaskWorktree[] | null; truncated: boolean; error: string }>({ list: null, truncated: false, error: "" });
  const seq = useRef(0);
  const refresh = useCallback(() => {
    const mine = ++seq.current;
    Files.Worktrees(root).then(
      (res) => mine === seq.current && setState({ list: res.worktrees ?? [], truncated: res.truncated, error: "" }),
      (err) => mine === seq.current && setState({ list: null, truncated: false, error: errorText(err) }),
    );
  }, [root]);
  useEffect(() => {
    if (!enabled) return;
    refresh();
    window.addEventListener("focus", refresh);
    const off = onGone(refresh);
    return () => {
      window.removeEventListener("focus", refresh);
      off();
      seq.current++;
    };
  }, [enabled, refresh]);
  return { ...state, refresh };
}

// Under an orch project in the sidebar: its task worktrees, one row per task
// id, each to open as the folder in use or to open a terminal in.
export function Worktrees({
  root,
  overview,
  hits,
  servers = [],
  onOpenWorktree,
  onOpenTerminal,
}: {
  root: string;
  overview?: FolderOverview;
  hits?: ProjectHits;
  servers?: readonly ServerInfo[];
  onOpenWorktree: (projectRoot: string, wt: TaskWorktree) => void;
  onOpenTerminal: (root: string) => void;
}) {
  const t = useT();
  const [unfolded, setUnfolded] = useState(false);
  const open = unfolded || (hits?.worktrees.size ?? 0) > 0; // a search that matched a worktree unfolds the list
  const all = overview?.worktrees ?? [];
  const rows = hits ? all.filter((w) => hits.worktrees.has(w.root)) : all;
  const link = "rounded-sm px-1 text-accent-soft/80 hover:text-accent-soft";
  return (
    <div className="pl-7 text-2xs text-muted-fg">
      <button type="button" aria-expanded={open} onClick={() => setUnfolded(!open)} className="flex h-6 items-center gap-1 hover:text-fg">
        {open ? <ChevronDown className="size-3" /> : <ChevronRight className="size-3" />}
        {t("worktrees.title")}
      </button>
      {open && !hits && all.length === 0 && <p className="px-1">{t("worktrees.none_project")}</p>}
      {open &&
        rows.map((raw) => {
          const wt: TaskWorktree = { taskId: raw.taskId, root: worktreeOpenRoot(root, raw), branch: raw.branch, legacy: raw.legacy }; // always the qualified root (D2)
          const host = worktreeHostLabel(wt.root, servers);
          return (
            <div key={wt.taskId} className="flex h-6 items-center gap-1">
              <span className="min-w-0 flex-1 truncate font-mono text-fg/80" title={host ? `${host}: ${wt.root}` : wt.root}>
                {wt.taskId}
                {host && <span className="ml-1 font-sans text-muted-fg">· {host}</span>}
              </span>
              <button type="button" className={link} onClick={() => onOpenWorktree(root, wt)}>
                {t("worktrees.row_open")}
              </button>
              <button type="button" className={link} onClick={() => onOpenTerminal(wt.root)}>
                {t("worktrees.open_terminal")}
              </button>
            </div>
          );
        })}
      {open && !hits && overview?.truncated &&<p className="px-1">{t("worktrees.truncated")}</p>}
    </div>
  );
}
