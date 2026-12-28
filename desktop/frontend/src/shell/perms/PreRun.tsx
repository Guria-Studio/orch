import { useCallback, useEffect, useLayoutEffect, useRef, useState } from "react";
import { isOwn, lostOwn, readPermissions, reloadPermissions, usePermissions } from "../../claudePerms";
import { t as tr, useT } from "../../i18n";
import { toastError } from "../../toasts";
import { informs, readAnswered, skippedCount, usableAnswered } from "./answered";
import { rowsOf } from "./rows";
import { RunCard, shownBy, WAIT_MS, type Open } from "./RunCard";

// Before a run: when claude agents would miss something the person has not
// answered yet, one card with it, asked between Start and the run. What was
// skipped stays behind one quiet line that opens the same card. A run is never
// held back by a read, or a preference, that fails or takes more than a moment.

// A press that ends with no run is never silent.
const notStarted = () => toastError(new Error(), () => tr("perms.not_started"));

type Opts = { tasks?: number; back?: () => HTMLElement | null };

/**
 * gate answers whether to start the run: true at once with no project to read;
 * look is what there is to ask, and ask shows it; card is what to draw.
 */
export function usePreRun(root: string, base: string | undefined, { tasks, back }: Opts = {}) {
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
      if (resolve.current) notStarted();
      answer(false);
    };
  }, [root, answer]);
  const look = useCallback(async (): Promise<Open | null> => {
    if (!base) return null;
    const read = await readPermissions(base, WAIT_MS);
    const applies = (p: typeof read) => !!p && (p.uses_claude || p.acp.length > 0);
    const seen = applies(read) ? usableAnswered(root) : null;
    const news = read && seen ? shownBy(read, seen) : null;
    return read && news && (rowsOf(news, read).length || news.unapproved.some(informs) || lostOwn(read).length || news.acp.some((a) => !a.approved && !a.left)) ? { perms: read, seen, run: true } : null;
  }, [root, base]);
  const ask = useCallback(
    (what: Open): Promise<boolean> => {
      if (shown.current !== root) {
        notStarted();
        return Promise.resolve(false);
      }
      return new Promise<boolean>((r) => {
        resolve.current = r;
        setOpen(what);
      });
    },
    [root],
  );
  // With nothing to ask, the run starts even if the panel is gone by now.
  const gate = useCallback((): true | Promise<boolean> => (base ? look().then((what) => (what ? ask(what) : true)) : true), [base, look, ask]);

  // The rules that card would ask about now.
  const asked = useCallback(
    () =>
      look().then((what) => {
        if (!what) return [];
        const news = shownBy(what.perms, what.seen);
        return [...rowsOf(news, what.perms).map((r) => r.item.rule ?? ""), ...news.unapproved.map((r) => r.rule ?? "")];
      }),
    [look],
  );

  const project = usePermissions(base ?? "", "");
  useEffect(() => {
    if (base) void reloadPermissions(base);
  }, [base]);
  const answered = project && (project.uses_claude || project.acp.length) ? readAnswered(root) : null;
  const skipped = project && answered ? skippedCount(project, answered) : 0;

  // orch's own were nobody's to approve: they are not counted, but the list
  // stays in reach while there is any, or one was taken back.
  const listed = (!!project?.uses_claude && (project.approved.length > 0 || lostOwn(project).length > 0)) || !!project?.acp.length || !!project?.undenied.length;
  const approved = project?.uses_claude ? project.approved.filter((r) => !isOwn(r)).length : 0;

  const agents = project?.acp.filter((a) => a.approved).length ?? 0;
  const granted = [approved ? t("perms.approved.line", { count: approved }) : "", agents ? t("perms.approved.agents", { count: agents }) : ""].filter(Boolean).join(" · ");

  // Agents left out whose tasks wait: the run's confirmation says so.
  const left = project?.acp.filter((a) => !a.approved && a.left && a.blocked_tasks.length > 0) ?? [];
  const show = () => project && setOpen({ perms: project, seen: null, run: false });

  // The line stays under its card, to take the focus back.
  const card = (
    <>
      {project && (skipped || listed) && !open?.run ? (
        <button type="button" onClick={show} className="mt-1 max-w-full cursor-pointer text-left [overflow-wrap:anywhere] text-sky-300 underline underline-offset-2 hover:text-sky-200">
          {skipped ? t("perms.skipped", { count: skipped }) : granted || t("perms.optional.title")}
          <span aria-hidden="true"> ›</span>
        </button>
      ) : null}
      {open && base ? <RunCard root={root} base={base} open={open} tasks={tasks} back={back} onChange={(perms) => setOpen((o) => o && { ...o, perms })} onAnswer={answer} /> : null}
    </>
  );
  return { gate, look, ask, asked, card, left, show };
}
