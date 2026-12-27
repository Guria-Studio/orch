import { forwardRef, useEffect, useState } from "react";
import { ArrowDown, ArrowUp, File, Folder, LoaderCircle, Pencil, Play, SquareSlash, Trash2, X } from "lucide-react";
import { Files } from "../../bindings/github.com/Guria-Studio/orch/desktop";
import { mentionRanges, rankPaths, type Cmd, type PathHit } from "../composer";
import { parseRoot } from "../hosts";
import { useT } from "../i18n";
import type { Img, QueueAction, QueueState } from "../promptQueue";

// The composer's menus, attachments and queue (the logic is in ../composer,
// ../promptQueue and ../promptHistory).

// ---- Menus ------------------------------------------------------------------

export type MenuRow = { key: string; icon: React.ReactNode; label: string; detail?: string; hint?: string };

// A list above the box: the active row follows the arrows (the composer's
// keys drive it), a click picks. `empty` is what shows when there is no row.
export function ComposerMenu({ title, rows, active, empty, loading, note, onPick, onHover }: { title: string; rows: MenuRow[]; active: number; empty?: string; loading?: boolean; note?: string; onPick: (i: number) => void; onHover: (i: number) => void }) {
  return (
    <div role="listbox" aria-label={title} className="absolute bottom-full left-0 z-30 mb-2 max-h-72 w-full overflow-y-auto rounded-xl border border-line-strong bg-sidebar p-1 text-[13px] shadow-xl shadow-black/40">
      <div className="flex items-center gap-1.5 px-2 pt-1 pb-1.5 text-2xs text-muted-fg">
        {title}
        {loading && <LoaderCircle className="size-3 animate-spin" />}
      </div>
      {rows.length === 0 ? (
        <div className="px-2 pb-2 text-xs text-muted-fg">{empty}</div>
      ) : (
        rows.map((r, i) => (
          <button
            key={r.key}
            type="button"
            role="option"
            aria-selected={i === active}
            // mousedown, not click: the box keeps its focus and caret
            onMouseDown={(e) => (e.preventDefault(), onPick(i))}
            onMouseEnter={() => onHover(i)}
            ref={(el) => void (i === active && el?.scrollIntoView({ block: "nearest" }))}
            className={`flex w-full items-center gap-2 rounded-md px-2 py-1.5 text-left ${i === active ? "bg-white/10 text-fg" : "text-fg/85"}`}
          >
            <span className="shrink-0 text-muted-fg">{r.icon}</span>
            <span className="shrink-0 font-medium">{r.label}</span>
            {r.hint && <span className="shrink-0 font-mono text-2xs text-accent-soft">{r.hint}</span>}
            {r.detail && <span className="min-w-0 truncate text-xs text-muted-fg">{r.detail}</span>}
          </button>
        ))
      )}
      {note && <div className="px-2 pt-1 pb-1.5 text-2xs text-muted-fg">{note}</div>}
    </div>
  );
}

export const commandRows = (cmds: Cmd[]): MenuRow[] =>
  cmds.map((c) => ({ key: c.name, icon: <SquareSlash className="size-3.5" />, label: `/${c.name}`, detail: c.description, hint: c.input?.hint || undefined }));

export const pathRows = (hits: PathHit[]): MenuRow[] =>
  hits.map((h) => {
    const dir = h.path.slice(0, h.path.length - h.name.length).replace(/\/$/, "");
    return {
      key: h.path,
      icon: h.dir ? <Folder className="size-3.5 text-accent-soft" /> : <File className="size-3.5" />,
      label: h.dir ? `${h.name}/` : h.name,
      detail: dir || undefined,
    };
  });

// What listing a path that is no folder answers (Go's ENOENT and ENOTDIR, as a
// server's orch passes them on).
const NO_FOLDER = /no such file or directory|not a directory/;

// The files and folders to mention for query (null: no @ being typed): the
// folder's top level for an empty query, else a search, debounced, ranked, at
// most 20. This Mac searches with Files.FindMentions. A server's orch has no
// such search: there a query with a "/" lists the folder before it, and any
// other finds files by name (Files.Find), so it is partial. failed: the search
// did not run, which is not the same as finding nothing.
export function useMentionSearch(root: string, query: string | null): { hits: PathHit[]; loading: boolean; partial: boolean; failed: boolean } {
  const [hits, setHits] = useState<PathHit[]>([]);
  const [loading, setLoading] = useState(false);
  const [failed, setFailed] = useState(false);
  const remote = !!root && parseRoot(root).host !== "local";
  useEffect(() => {
    setFailed(false);
    if (query === null || !root) {
      setHits([]);
      setLoading(false);
      return;
    }
    let cancelled = false;
    setLoading(true);
    const timer = window.setTimeout(
      () => {
        const q = query.trim();
        const slash = q.lastIndexOf("/");
        const search = !q ? Files.List(root, "") : !remote ? Files.FindMentions(root, q) : slash < 0 ? Files.Find(root, q) : Files.List(root, q.slice(0, slash));
        search.then(
          (found) => {
            if (cancelled) return;
            setHits(rankPaths((found ?? []).map((e) => ({ path: e.path, name: e.name, dir: e.dir })), q));
            setLoading(false);
          },
          (err) => {
            if (cancelled) return;
            setHits([]);
            // A folder that is not there has nothing in it: the search did run.
            setFailed(!(slash >= 0 && NO_FOLDER.test(String(err))));
            setLoading(false);
          },
        );
      },
      remote ? 250 : 120, // a server walks its whole tree over ssh
    );
    return () => {
      cancelled = true;
      window.clearTimeout(timer);
    };
  }, [root, query, remote]);
  const q = query?.trim() ?? "";
  return { hits, loading, failed, partial: remote && !!q && !q.includes("/") };
}

// ---- Mentions in the box ----------------------------------------------------

// The text again, behind the transparent textarea, with each mention's token
// marked: the box stays a plain textarea. Same font, padding and wrapping.
export const MentionBackdrop = forwardRef<HTMLDivElement, { text: string; mentions: string[]; className: string }>(function MentionBackdrop({ text, mentions, className }, ref) {
  const parts: React.ReactNode[] = [];
  let at = 0;
  for (const r of mentionRanges(text, mentions)) {
    parts.push(text.slice(at, r.start));
    parts.push(
      <mark key={r.start} className="rounded-sm bg-accent/25 text-transparent">
        {text.slice(r.start, r.end)}
      </mark>,
    );
    at = r.end;
  }
  parts.push(text.slice(at) + "\n"); // a trailing newline still takes a line
  return (
    <div ref={ref} aria-hidden className={`pointer-events-none absolute inset-0 overflow-hidden break-words whitespace-pre-wrap text-transparent ${className}`}>
      {parts}
    </div>
  );
});

// ---- Images -----------------------------------------------------------------

export function ImageStrip({ images, onRemove }: { images: Img[]; onRemove: (id: string) => void }) {
  const t = useT();
  if (!images.length) return null;
  return (
    <div className="flex flex-wrap gap-2 px-3 pt-3">
      {images.map((img) => (
        <div key={img.id} className="group/img relative size-14 overflow-hidden rounded-lg border border-line-strong bg-bg">
          <img src={`data:${img.mimeType};base64,${img.data}`} alt={img.name} title={img.name} className="size-full object-cover" />
          <button
            type="button"
            aria-label={t("chat.images.remove", { name: img.name })}
            title={t("chat.images.remove", { name: img.name })}
            onClick={() => onRemove(img.id)}
            className="absolute top-0.5 right-0.5 flex size-4 items-center justify-center rounded-full bg-black/70 text-white opacity-80 hover:opacity-100"
          >
            <X className="size-3" />
          </button>
        </div>
      ))}
    </div>
  );
}

// ---- Queue ------------------------------------------------------------------

// The follow-ups waiting for the turn to end: each can be edited, deleted or
// moved; after Stop the queue waits for "Send next".
export function QueuePanel({ queue, onAction }: { queue: QueueState; onAction: (a: QueueAction) => void }) {
  const t = useT();
  const [editing, setEditing] = useState<{ id: string; text: string } | null>(null);
  if (!queue.items.length) return null;
  const n = queue.items.length;
  return (
    <div className="mb-2 rounded-xl border border-line bg-card/70 p-2 text-xs" aria-label={t("chat.queue.title", { count: n })}>
      <div className="flex items-center gap-2 px-1 pb-1.5 text-2xs text-muted-fg">
        <span className="font-medium text-fg/85">{t("chat.queue.title", { count: n })}</span>
        <span className="min-w-0 truncate">{t(queue.paused ? "chat.queue.paused" : "chat.queue.auto")}</span>
        {queue.paused && (
          <button type="button" onClick={() => onAction({ type: "resume" })} className="ml-auto flex shrink-0 items-center gap-1 rounded-md bg-accent px-2 py-0.5 text-white hover:bg-accent/90">
            <Play className="size-3" />
            {t("chat.queue.send_next")}
          </button>
        )}
      </div>
      <ol className="space-y-1">
        {queue.items.map((q, i) => (
          <li key={q.id} className="rounded-lg border border-line bg-bg/60 px-2 py-1.5">
            {editing?.id === q.id ? (
              <div className="flex flex-col gap-1.5">
                <textarea
                  autoFocus
                  value={editing.text}
                  onChange={(e) => setEditing({ id: q.id, text: e.target.value })}
                  onKeyDown={(e) => {
                    if (e.key === "Escape") setEditing(null);
                    if (e.key === "Enter" && !e.shiftKey && !e.nativeEvent.isComposing && editing.text.trim()) {
                      e.preventDefault();
                      onAction({ type: "edit", id: q.id, text: editing.text });
                      setEditing(null);
                    }
                  }}
                  rows={2}
                  className="w-full resize-none rounded-md border border-line-strong bg-bg px-2 py-1 text-xs outline-none focus:border-accent/60"
                />
                <div className="flex justify-end gap-1.5 text-2xs">
                  <button type="button" onClick={() => setEditing(null)} className="rounded-md border border-line-strong px-2 py-0.5 hover:bg-white/5">
                    {t("common.cancel")}
                  </button>
                  <button
                    type="button"
                    disabled={!editing.text.trim()}
                    onClick={() => (onAction({ type: "edit", id: q.id, text: editing.text }), setEditing(null))}
                    className="rounded-md bg-accent px-2 py-0.5 text-white hover:bg-accent/90 disabled:opacity-50"
                  >
                    {t("common.save")}
                  </button>
                </div>
              </div>
            ) : (
              <div className="flex items-start gap-2">
                <span className="mt-px shrink-0 text-2xs text-muted-fg tabular-nums">{i + 1}</span>
                <span className="line-clamp-2 min-w-0 flex-1 break-words whitespace-pre-wrap text-fg/90">{q.text || " "}</span>
                {q.images.length > 0 && <span className="shrink-0 text-2xs text-muted-fg">{t("chat.queue.images", { count: q.images.length })}</span>}
                <span className="flex shrink-0 items-center gap-0.5 text-muted-fg">
                  <IconAction label={t("chat.queue.up")} disabled={i === 0} onClick={() => onAction({ type: "move", id: q.id, to: i - 1 })}>
                    <ArrowUp className="size-3" />
                  </IconAction>
                  <IconAction label={t("chat.queue.down")} disabled={i === n - 1} onClick={() => onAction({ type: "move", id: q.id, to: i + 1 })}>
                    <ArrowDown className="size-3" />
                  </IconAction>
                  <IconAction label={t("common.edit")} onClick={() => setEditing({ id: q.id, text: q.text })}>
                    <Pencil className="size-3" />
                  </IconAction>
                  <IconAction label={t("common.delete")} onClick={() => onAction({ type: "remove", id: q.id })}>
                    <Trash2 className="size-3" />
                  </IconAction>
                </span>
              </div>
            )}
          </li>
        ))}
      </ol>
    </div>
  );
}

function IconAction({ label, disabled, onClick, children }: { label: string; disabled?: boolean; onClick: () => void; children: React.ReactNode }) {
  return (
    <button type="button" aria-label={label} title={label} disabled={disabled} onClick={onClick} className="rounded p-1 hover:bg-white/10 hover:text-fg disabled:opacity-30 disabled:hover:bg-transparent">
      {children}
    </button>
  );
}
