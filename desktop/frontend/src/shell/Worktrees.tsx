import { useCallback, useEffect, useRef, useState } from "react";
import { Files } from "../../bindings/github.com/Guria-Studio/orch/desktop";
import type { TaskWorktree } from "../models";
import { errorText } from "../coded";
import { onGone } from "../worktrees";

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
