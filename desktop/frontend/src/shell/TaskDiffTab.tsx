import { lazy, Suspense, useEffect, useRef, useState } from "react";
import { Git } from "../../bindings/github.com/Guria-Studio/orch/desktop";
import type { TaskDiffEntry, TaskDiffList, TaskDiffSides } from "../../bindings/github.com/Guria-Studio/orch/desktop/models";
import { onceLoader } from "../chunkLoad";
import { causeOf, codedText, errorText } from "../coded";
import { useT } from "../i18n";
import { fileLabel, fileNotice, statusLabelKey, statusLetter } from "../taskDiffView";
import { ErrorBoundary } from "./ErrorBoundary";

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

export function TaskDiffTab({ root, task }: { root: string; task: string }) {
  const t = useT();
  const [list, setList] = useState<TaskDiffList | null>(null);
  const [error, setError] = useState("");
  const [picked, setPicked] = useState<Picked | null>(null);
  const seq = useRef(0);
  // Bumped by Retry so this owner renders again and picks up the fresh lazy editor.
  const [, setRetries] = useState(0);

  useEffect(() => {
    setList(null);
    setError("");
    setPicked(null);
    let live = true;
    Git.TaskDiff(root, task).then(
      (l) => live && setList(l),
      (err) => live && setError(failText(err, t("taskdiff.failed"))),
    );
    return () => {
      live = false;
    };
  }, [root, task]);

  const choose = (entry: TaskDiffEntry) => {
    if (!list) return;
    const n = ++seq.current;
    setPicked({ entry, sides: null, error: "" });
    Git.TaskDiffFile(root, task, entry, list.mergeBase, list.head).then(
      (sides) => n === seq.current && setPicked({ entry, sides, error: "" }),
      (err) => n === seq.current && setPicked({ entry, sides: null, error: failText(err, t("taskdiff.file_failed")) }),
    );
  };

  if (error) return <Message tone="error">{error}</Message>;
  if (!list) return <Message>{t("taskdiff.loading")}</Message>;
  if (list.errorCode || list.error) return <Message tone="error">{codedText(list.errorCode, list.params, list.error ?? "")}</Message>;
  const files = list.files ?? [];
  if (files.length === 0) return <Message>{t("taskdiff.no_files")}</Message>;

  return (
    <div className="flex h-full min-h-0">
      <nav aria-label={t("taskdiff.files")} className="flex w-72 shrink-0 flex-col overflow-y-auto border-r border-line">
        {list.truncated && <p className="border-b border-line px-3 py-1.5 text-2xs text-amber-300">{t("taskdiff.truncated")}</p>}
        <ul>
          {files.map((f) => {
            const on = picked?.entry.path === f.path;
            return (
              <li key={`${f.oldPath ?? ""}>${f.path}`}>
                <button
                  type="button"
                  aria-current={on ? "true" : undefined}
                  onClick={() => choose(f)}
                  className={`flex w-full items-center gap-2 px-3 py-1 text-left font-mono text-xs hover:bg-muted ${on ? "bg-muted" : ""}`}
                >
                  <span className="w-4 shrink-0 text-center text-2xs" title={t(statusLabelKey(f.status))}>
                    {statusLetter(f.status)}
                  </span>
                  <span className="min-w-0 truncate" title={fileLabel(f)}>
                    {fileLabel(f)}
                  </span>
                </button>
              </li>
            );
          })}
        </ul>
      </nav>
      <div className="min-h-0 min-w-0 flex-1">{body(picked, t, () => setRetries((n) => n + 1))}</div>
    </div>
  );
}

function body(picked: Picked | null, t: ReturnType<typeof useT>, rerender: () => void) {
  if (!picked) return <Message>{t("taskdiff.pick")}</Message>;
  if (picked.error) return <Message tone="error">{picked.error}</Message>;
  if (!picked.sides) return <Message>{t("taskdiff.loading")}</Message>;
  const notice = fileNotice(picked.sides);
  if (notice) return <Message>{t(`taskdiff.notice.${notice}`)}</Message>;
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
