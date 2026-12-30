import { lazy, Suspense, useEffect, useId, useRef, useState } from "react";
import { Git } from "../../bindings/github.com/Guria-Studio/orch/desktop";
import type { TaskDiffEntry, TaskDiffList, TaskDiffSides } from "../models";
import { onceLoader } from "../chunkLoad";
import { causeOf, codedText, errorText } from "../coded";
import { useT } from "../i18n";
import { canOpenFile, entryNotice, fileLabel, headerOf, listNotice, moveSelection, noticeOf, statusLabelKey, statusLetter } from "../taskDiffView";
import { ErrorBoundary } from "./ErrorBoundary";
import { useOnReturn } from "../reread";

// A task's changes against its base: the list of files, and the one chosen in
// Monaco's diff editor. This module stays in the main bundle, so it reaches
// Monaco only through the lazy import below.
const loadEditor = onceLoader(() => import("./TaskDiffEditor"));
// A rejected lazy() stays rejected, so a failed one swaps itself for a new one.
const editorLazy = () =>
  lazy(() =>
    loadEditor().catch((err: unknown) => {
      TaskDiffEditor = editorLazy();
      throw err;
    }),
  );
let TaskDiffEditor = editorLazy();

// A coded failure in the current language; anything else (a rejected call with
// no code) as the given localized text, never the raw exception.
const failText = (err: unknown, fallback: string) => (causeOf(err) ? errorText(err) : fallback);

type Picked = { entry: TaskDiffEntry; sides: TaskDiffSides | null; error: string };

export function TaskDiffTab({ root, task, onOpenFile }: { root: string; task: string; onOpenFile?: (worktreeRoot: string, path: string) => void }) {
  const t = useT();
  const [list, setList] = useState<TaskDiffList | null>(null);
  const [error, setError] = useState("");
  const [picked, setPicked] = useState<Picked | null>(null);
  // The marked file: the listbox's active option, which the arrows move and
  // Enter opens. -1 is none.
  const [cursor, setCursor] = useState(-1);
  // Bumped by Refresh (FR-27): Git.TaskDiff is asked again.
  const [loads, setLoads] = useState(0);
  const seq = useRef(0);
  // Counts the reads of the list, so one asked before Refresh is dropped.
  const listSeq = useRef(0);
  // Bumped by Retry so this owner renders again and picks up the fresh lazy editor.
  const [, setRetries] = useState(0);

  useEffect(() => {
    setList(null);
    setError("");
    setPicked(null);
    setCursor(-1);
    seq.current++;
    listSeq.current++;
    let live = true;
    Git.TaskDiff(root, task).then(
      (l) => live && setList(l),
      (err) => live && setError(failText(err, t("taskdiff.failed"))),
    );
    return () => {
      live = false;
    };
  }, [root, task, loads]);

  // The marked option stays in view when the arrows move it past the pane's edge.
  const marked = useRef<HTMLLIElement>(null);
  useEffect(() => {
    marked.current?.scrollIntoView?.({ block: "nearest" });
  }, [cursor]);
  const listbox = useRef<HTMLUListElement>(null);
  const ids = useId();
  const optionId = (i: number) => `${ids}-file-${i}`;

  const refresh = () => setLoads((n) => n + 1);

  // Back on the window: the list and the open file are read again, and only
  // what differs is redrawn. A read that fails keeps what is shown, and one
  // still on its way is left to answer.
  const rereading = useRef(false);
  const reread = async () => {
    if (rereading.current || (!list && !error)) return;
    rereading.current = true;
    const n = ++listSeq.current;
    const m = seq.current; // a file chosen meanwhile is left alone
    try {
      const next = await Git.TaskDiff(root, task);
      if (n !== listSeq.current) return;
      const files = next.files ?? [];
      if (JSON.stringify(next) !== JSON.stringify(list)) {
        setError("");
        setList(next);
        setCursor((c) => files.findIndex((f) => f.path === list?.files?.[c]?.path));
      }
      // One still being read answers for itself.
      if (m !== seq.current || !picked || (!picked.sides && !picked.error)) return;
      const entry = files.find((f) => f.path === picked.entry.path);
      if (!entry) return setPicked(null);
      const sides = await Git.TaskDiffFile(root, task, entry, next.mergeBase, next.head);
      if (m !== seq.current || n !== listSeq.current) return;
      if (JSON.stringify([entry, sides]) !== JSON.stringify([picked.entry, picked.sides])) setPicked({ entry, sides, error: "" });
    } catch {
      // Refresh says why, when asked.
    } finally {
      rereading.current = false;
    }
  };
  useOnReturn(() => void reread());

  const choose = (entry: TaskDiffEntry) => {
    if (!list) return;
    const n = ++seq.current;
    setPicked({ entry, sides: null, error: "" });
    Git.TaskDiffFile(root, task, entry, list.mergeBase, list.head).then(
      (sides) => n === seq.current && setPicked({ entry, sides, error: "" }),
      (err) => n === seq.current && setPicked({ entry, sides: null, error: failText(err, t("taskdiff.file_failed")) }),
    );
  };

  // Refresh stays reachable on every outcome, so a failed or stale list can be asked for again.
  const refreshButton = (
    <button type="button" onClick={refresh} className="shrink-0 rounded-md border border-line-strong px-2 py-0.5 text-xs hover:bg-white/8">
      {t("common.refresh")}
    </button>
  );
  const frame = (content: React.ReactNode, header?: React.ReactNode) => (
    <div className="flex h-full min-h-0 flex-col">
      <div className="flex shrink-0 items-center justify-between gap-3 border-b border-line px-3 py-1.5 text-xs">
        <div className="flex min-w-0 flex-wrap items-baseline gap-x-2 gap-y-0.5 text-muted-fg" data-testid="taskdiff-header">
          {header}
          {list?.source.liveOff && <span className="text-amber-300">{t("taskdiff.live_off")}</span>}
        </div>
        {refreshButton}
      </div>
      <div className="min-h-0 flex-1">{content}</div>
    </div>
  );

  if (error) return frame(<Message tone="error">{error}</Message>);
  if (!list) return frame(<Message>{t("taskdiff.loading")}</Message>);
  if (list.errorCode || list.error) return frame(<Message tone="error">{codedText(list.errorCode, list.params, list.error ?? "")}</Message>);
  const head = headerOf(list);
  // Three items in a wrapping row, so neither a narrow pane nor a long base ref
  // clips the merge-base; the short sha carries the full one as its title.
  const header = head.mode === "merged" ? (
    <span className="break-all text-fg" title={list.source.commit}>{t("taskdiff.header.merged", { base: head.baseRef, commit: head.commit })}</span>
  ) : (
    <>
      <span className="text-fg">{t(`taskdiff.header.${head.mode}`)}</span>
      <span className="break-all">{t("taskdiff.header.base", { base: head.baseRef })}</span>
      <span title={list.mergeBase}>{t("taskdiff.header.merge_base", { sha: head.mergeBase })}</span>
    </>
  );
  const files = list.files ?? [];
  if (files.length === 0) return frame(<Message>{t("taskdiff.no_files")}</Message>, header);

  // A listbox (NFR-12): focus stays on the list and aria-activedescendant names
  // the marked option, so a screen reader announces the file Enter will open.
  const onKeyDown = (e: React.KeyboardEvent) => {
    if (e.key === "ArrowDown" || e.key === "ArrowUp") {
      e.preventDefault();
      setCursor((c) => moveSelection(c, e.key === "ArrowDown" ? 1 : -1, files.length));
    } else if (e.key === "Enter" && cursor >= 0 && cursor < files.length) {
      e.preventDefault();
      choose(files[cursor]);
    }
  };
  const cut = listNotice(list) && noticeOf("truncated");
  const openable = onOpenFile && picked && canOpenFile(head, picked.entry);

  return frame(
    <div className="flex h-full min-h-0">
      <nav className="flex w-72 shrink-0 flex-col overflow-y-auto border-r border-line">
        {cut && <p className="border-b border-line px-3 py-1.5 text-2xs text-amber-300">{codedText(cut.code, cut.params, cut.text)}</p>}
        <ul
          ref={listbox}
          role="listbox"
          tabIndex={0}
          aria-label={t("taskdiff.files")}
          aria-activedescendant={cursor >= 0 && cursor < files.length ? optionId(cursor) : undefined}
          onKeyDown={onKeyDown}
          onFocus={() => setCursor((c) => moveSelection(c, 0, files.length))}
          className="outline-none focus-visible:ring-1 focus-visible:ring-inset focus-visible:ring-line-strong"
        >
          {files.map((f, i) => {
            const on = picked?.entry.path === f.path;
            const at = i === cursor;
            return (
              <li
                key={`${f.oldPath ?? ""}>${f.path}`}
                id={optionId(i)}
                role="option"
                aria-selected={at}
                // Its name says the status in words: the letter alone reads as a stray character.
                aria-label={`${t(statusLabelKey(f.status))} ${fileLabel(f)}`}
                aria-current={on ? "true" : undefined}
                ref={at ? marked : undefined}
                onClick={() => {
                  setCursor(i);
                  listbox.current?.focus();
                  choose(f);
                }}
                className={`flex w-full cursor-default items-center gap-2 border-l-2 px-3 py-1 text-left font-mono text-xs hover:bg-muted ${on ? "bg-muted" : ""} ${at ? "border-l-accent bg-muted/60 text-fg" : "border-l-transparent"}`}
              >
                <span aria-hidden className="w-4 shrink-0 text-center text-2xs" title={t(statusLabelKey(f.status))}>
                  {statusLetter(f.status)}
                </span>
                <span className="min-w-0 truncate" title={fileLabel(f)}>
                  {fileLabel(f)}
                </span>
              </li>
            );
          })}
        </ul>
      </nav>
      <div className="flex min-h-0 min-w-0 flex-1 flex-col">
        {openable && (
          <div className="flex shrink-0 justify-end border-b border-line px-3 py-1">
            <button type="button" onClick={() => onOpenFile(head.root, picked.entry.path)} className="rounded-md border border-line-strong px-2 py-0.5 text-xs hover:bg-white/8">
              {t("taskdiff.open_editor")}
            </button>
          </div>
        )}
        <div className="min-h-0 flex-1">{body(picked, t, () => setRetries((n) => n + 1))}</div>
      </div>
    </div>,
    header,
  );
}

function body(picked: Picked | null, t: ReturnType<typeof useT>, rerender: () => void) {
  if (!picked) return <Message>{t("taskdiff.pick")}</Message>;
  const notice = entryNotice(picked.sides, picked.error);
  if (notice === "error") return <Message tone="error">{picked.error}</Message>;
  if (!picked.sides) return <Message>{t("taskdiff.loading")}</Message>;
  if (notice) {
    const n = noticeOf(notice);
    return <Message>{codedText(n.code, n.params, n.text)}</Message>;
  }
  const { entry, sides } = picked;
  return (
    <ErrorBoundary fallback={(_err, reset) => (
        <Failed
          onRetry={() => {
            reset();
            rerender();
          }}
        />
      )}>
      <Suspense fallback={<Message>{t("taskdiff.loading")}</Message>}>
        <TaskDiffEditor path={entry.path} sides={sides} />
      </Suspense>
    </ErrorBoundary>
  );
}

function Failed({ onRetry }: { onRetry: () => void }) {
  const t = useT();
  return (
    <Message tone="error">
      <span>{t("taskdiff.editor_failed")}</span>
      <button type="button" onClick={onRetry} className="mt-2 block rounded-md border border-line-strong px-2 py-1 text-xs hover:bg-white/8">
        {t("common.retry")}
      </button>
    </Message>
  );
}

function Message({ children, tone }: { children: React.ReactNode; tone?: "error" }) {
  return (
    <div role={tone === "error" ? "alert" : undefined} className={`flex h-full flex-col items-center justify-center px-6 text-center text-sm ${tone === "error" ? "text-red-300" : "text-muted-fg"}`}>
      {children}
    </div>
  );
}
