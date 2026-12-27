import { useMemo, useState, type KeyboardEvent } from "react";
import { decide } from "../decision";
import { LoaderCircle } from "lucide-react";
import type { ProjectTasks, Task } from "../api";
import { fmt, useT } from "../i18n";
import { replyMessage, taskBase } from "../taskApi";
import { cancelBox, cut, draftsKey, MAX_COMMENTS, MAX_TEXT, removeEntry, saveBox, savedCount, sendComments, staleIds, typeInBox, useDrafts, type Entry } from "../taskComments";
import type { TaskDiff } from "../taskDiff";
import { toast } from "../toasts";

// The box on a diff line, and the drafts under the diff with their send.

// The box opened by hand takes the focus; one drawn again does not.
let wanted = "";
export const focusBox = (id: string) => (wanted = id);

/** done runs before the box goes, so the focus can go back to its line. */
export function CommentBox({ owner, entry, done }: { owner: string; entry: Entry; done?: (box: HTMLElement) => void }) {
  const t = useT();
  const { entries } = useDrafts(owner);
  const [text, setText] = useState(entry.typing ?? "");
  const full = !entry.text && savedCount(entries) >= MAX_COMMENTS;
  const leave = (el: HTMLElement, how: (owner: string, id: string) => void) => {
    done?.(el);
    how(owner, entry.id);
  };
  const save = (el: HTMLElement) => {
    if (text.trim() && !full) leave(el, saveBox);
  };
  const keys = (e: KeyboardEvent<HTMLTextAreaElement>) => {
    if (e.key === "Enter" && (e.metaKey || e.ctrlKey)) save(e.currentTarget);
    else if (e.key === "Escape") leave(e.currentTarget, cancelBox);
    else return;
    e.preventDefault();
    e.stopPropagation();
  };
  return (
    <div className="flex flex-col gap-1 border-y border-accent/30 bg-card px-2 py-1.5 font-sans text-xs whitespace-normal">
      <textarea
        rows={2}
        ref={(el) => {
          if (el && wanted === entry.id) {
            wanted = "";
            el.focus();
          }
        }}
        value={text}
        onChange={(e) => {
          const next = cut(e.target.value, MAX_TEXT);
          setText(next);
          typeInBox(owner, entry.id, next);
        }}
        onKeyDown={keys}
        aria-label={t("tasks.comment_placeholder")}
        placeholder={t("tasks.comment_placeholder")}
        className="block min-h-10 w-full resize-y rounded-md border border-line-strong bg-bg px-2 py-1 text-xs outline-none select-text placeholder:text-muted-fg/60 focus:border-accent/60"
      />
      {full && <p className="text-amber-300">{t("tasks.comment_limit", { max: MAX_COMMENTS })}</p>}
      <div className="flex items-center justify-end gap-1.5">
        <span className="mr-auto text-3xs tabular-nums text-muted-fg">
          {Array.from(text).length} / {MAX_TEXT}
        </span>
        <button type="button" onClick={(e) => leave(e.currentTarget, cancelBox)} className="h-6 rounded-md px-2 text-2xs text-muted-fg hover:text-fg">
          {t("common.cancel")}
        </button>
        <button type="button" disabled={!text.trim() || full} onClick={(e) => save(e.currentTarget)} className="h-6 rounded-md bg-accent px-2 text-2xs font-medium text-white hover:bg-accent/90 disabled:opacity-40">
          {t("tasks.comment_save")}
        </button>
      </div>
    </div>
  );
}

export function CommentDrafts({ project, task, diff, onChanged }: { project: ProjectTasks; task: Task; diff: TaskDiff | null; onChanged: () => void }) {
  const t = useT();
  const owner = draftsKey(project, task.id);
  const { entries, error, sending } = useDrafts(owner);
  // Without a diff (loading, or refused) no line is known to have changed.
  const stale = useMemo(() => (diff && entries.length ? staleIds(diff.files, entries) : new Set<string>()), [diff, entries]);
  const count = savedCount(entries);
  const listed = entries.filter((e) => e.text || stale.has(e.id));
  const running = task.status === "in-progress";
  const next = task.merged_locally || diff?.commit ? "tasks.comments_reopens" : task.status === "done" ? "tasks.comments_done" : "tasks.comments_goes_on";
  const send = async () => {
    const first = entries.find((e) => e.text)?.text ?? "";
    const reply = await sendComments(owner, taskBase(project, task.id));
    if (!reply) return;
    void decide(taskBase(project, task.id), task, "sent_back", first, async () => {});
    toast("success", replyMessage(reply, t("tasks.comments_sent")));
    onChanged();
  };

  return (
    <section aria-label={t("tasks.comments_title")} className="flex flex-col gap-1.5 border-t border-line px-3 py-2.5">
      <h3 className="text-2xs font-medium text-muted-fg">{t("tasks.comments_title")}</h3>
      <p className="text-2xs text-muted-fg">{t("tasks.comments_limits", { count, max: MAX_COMMENTS, chars: fmt.number(MAX_TEXT) })}</p>
      {listed.length === 0 && <p className="text-muted-fg">{t("tasks.comments_empty")}</p>}
      {listed.length > 0 && (
        <ul className="flex flex-col gap-1.5">
          {listed.map((e) => (
            <li key={e.id} className="rounded-md border border-line p-2">
              <p className="font-mono text-2xs break-all text-muted-fg select-text">
                {e.path}:{e.side === "old" ? "−" : ""}
                {e.line}
              </p>
              <p className="truncate font-mono text-2xs text-muted-fg/70">{e.code}</p>
              {e.text && <p className="break-words whitespace-pre-wrap text-fg/90 select-text">{e.text}</p>}
              {stale.has(e.id) && <p className="text-2xs text-amber-300">{t("tasks.comment_stale")}</p>}
              {stale.has(e.id) && e.typing !== undefined && <CommentBox owner={owner} entry={e} />}
              <button type="button" onClick={() => removeEntry(owner, e.id)} className="mt-1 rounded border border-line-strong px-2 py-0.5 text-2xs text-muted-fg hover:bg-white/8">
                {t("tasks.comment_remove")}
              </button>
            </li>
          ))}
        </ul>
      )}
      {count > 0 && <p className="text-muted-fg">{t(next)}</p>}
      {running && count > 0 && <p className="text-amber-300">{t("tasks.comments_running")}</p>}
      {error && (
        <p role="alert" className="max-h-32 overflow-y-auto break-words text-red-300 select-text">
          {error.old ? t("tasks.comments_old_server") : t("tasks.comments_failed", { error: error.detail })}
        </p>
      )}
      {count > 0 && (
        <button type="button" disabled={sending || running} onClick={() => void send()} className="inline-flex h-7 items-center gap-1.5 self-end rounded-md bg-accent px-2.5 text-xs font-medium text-white hover:bg-accent/90 disabled:opacity-40">
          {sending && <LoaderCircle className="size-3 animate-spin" />} {t("tasks.comments_send", { count })}
        </button>
      )}
    </section>
  );
}
