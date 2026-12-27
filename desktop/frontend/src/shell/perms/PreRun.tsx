import { useCallback, useEffect, useLayoutEffect, useRef, useState } from "react";
import { readPermissions, reloadPermissions, usePermissions } from "../../claudePerms";
import { useT } from "../../i18n";
import { readAnswered, skippedCount, usableAnswered } from "./answered";
import { rowsOf } from "./rows";
import { RunCard, shownBy, WAIT_MS, type Open } from "./RunCard";

// Before a run: when claude agents would miss something the person has not
// answered yet, one card with it, asked between Start and the run. What was
// skipped stays behind one quiet line that opens the same card. A run is never
// held back by a read, or a preference, that fails or takes more than a moment.

/** gate answers whether to start the run: true at once with no project to read; card is what to draw meanwhile. */
export function usePreRun(root: string, base: string | undefined) {
  const t = useT();
  const [open, setOpen] = useState<Open | null>(null);
  const resolve = useRef<((go: boolean) => void) | null>(null);
  const answer = useCallback((go: boolean) => {
    const r = resolve.current;
    resolve.current = null;
    setOpen(null);
    r?.(go);
  }, []);
  const shown = useRef<string | null>(null); // the panel's root now, null once it is gone
  useLayoutEffect(() => {
    shown.current = root;
    return () => {
      shown.current = null;
      answer(false);
    };
  }, [root, answer]);
  const gate = useCallback((): true | Promise<boolean> => {
    if (!base) return true;
    return readPermissions(base, WAIT_MS).then((read) => {
      // With nothing to ask, the run starts even if the panel is gone by now.
      const seen = read?.uses_claude ? usableAnswered(root) : null;
      const news = read && seen ? shownBy(read, seen) : null;
      if (!read || !news || !(rowsOf(news).length || news.unapproved.length)) return true;
      if (shown.current !== root) return false;
      return new Promise<boolean>((r) => {
        resolve.current = r;
        setOpen({ perms: read, seen, run: true });
      });
    });
  }, [root, base]);

  const project = usePermissions(base ?? "", "");
  useEffect(() => {
    if (base) void reloadPermissions(base);
  }, [base]);
  const answered = project?.uses_claude ? readAnswered(root) : null;
  const skipped = project && answered ? skippedCount(project, answered) : 0;

  const approved = project?.uses_claude ? project.approved.length : 0;

  const card =
    open && base ? (
      <RunCard root={root} base={base} open={open} onChange={(perms) => setOpen((o) => o && { ...o, perms })} onAnswer={answer} />
    ) : project && (skipped || approved) ? (
      <button type="button" onClick={() => setOpen({ perms: project, seen: null, run: false })} className="mt-1 max-w-full cursor-pointer text-left [overflow-wrap:anywhere] text-sky-300 underline underline-offset-2 hover:text-sky-200">
        {skipped ? t("perms.skipped", { count: skipped }) : t("perms.approved.line", { count: approved })}
        <span aria-hidden="true"> ›</span>
      </button>
    ) : null;
  return { gate, card };
}
