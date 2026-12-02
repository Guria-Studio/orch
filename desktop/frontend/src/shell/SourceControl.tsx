import { useEffect, useRef, useState } from "react";
import { ArrowDown, ArrowUp, ChevronDown, ChevronRight, FileDiff, FileText, GitBranch, Minus, Plus, RefreshCw, Undo2 } from "lucide-react";
import { Git } from "../../bindings/github.com/Guria-Studio/orch/desktop";
import type { DiscardFacts, GitChange } from "../../bindings/github.com/Guria-Studio/orch/desktop/models";
import { type ScmStatus, commitBlock, groupChanges, notifyGitChanged, splitPath, statusColor, statusLetter, totalChanges, type Group } from "../scm";
import { IconButton } from "./bits";

// Every string the panel shows, in one place for a translation pass.
const L = {
  title: "Source Control",
  refresh: "Refresh",
  loading: "Reading changes…",
  retry: "Retry",
  notRepo: "Not a git repository",
  notRepoHint: "Source Control reads a repository from its top folder. Add that folder to see its changes.",
  noCommits: "No commits yet: the first commit is made from the staged files.",
  detached: (h: string) => `HEAD detached at ${h}`,
  messagePlaceholder: "Message (⌘Enter to commit)",
  commit: "Commit",
  commitDone: (hash: string, summary: string) => `Committed ${hash}${summary ? `: ${summary}` : ""}`,
  hookOutput: "Output of git and its hooks",
  clean: "No changes",
  truncated: "Only the first 5000 untracked files are listed.",
  conflictsHelp: "These files have merge conflicts. Resolve them in your editor or a terminal; orch does not edit them here.",
  stage: "Stage",
  unstage: "Unstage",
  stageAll: "Stage all",
  unstageAll: "Unstage all",
  discard: "Discard changes",
  openDiff: "Open changes",
  openFile: "Open file",
  cancel: "Cancel",
  discardTitle: "Discard changes?",
  discardGo: "Discard",
  discardUntracked: "Move to Trash",
  working: "Working…",
};

// Commit messages survive switching tabs and folders: one draft per folder.
const drafts = new Map<string, string>();

// The sidebar's Source Control panel: the folder's branch, its changes in
// groups, and a box to commit what is staged. A row opens that file's diff as
// a tab; the actions on it stage, unstage or discard.
export function SourceControl({
  root,
  status,
  error,
  refresh,
  onOpenDiff,
  onOpenFile,
}: {
  root: string;
  status: ScmStatus | null;
  error: string;
  refresh: () => Promise<void>;
  onOpenDiff: (path: string, staged: boolean) => void;
  onOpenFile: (path: string) => void;
}) {
  const [message, setMessage] = useState(() => drafts.get(root) ?? "");
  const [busy, setBusy] = useState(false);
  const [committing, setCommitting] = useState(false);
  const [failure, setFailure] = useState<{ error: string; hook: string } | null>(null);
  const [done, setDone] = useState("");
  const [actionError, setActionError] = useState("");
  const [discard, setDiscard] = useState<DiscardFacts | null>(null);
  const [folded, setFolded] = useState<Set<string>>(new Set());
  const list = useRef<HTMLDivElement>(null);

  useEffect(() => {
    setMessage(drafts.get(root) ?? "");
    setFailure(null);
    setDone("");
    setActionError("");
    setDiscard(null);
  }, [root]);
  const edit = (v: string) => {
    setMessage(v);
    drafts.set(root, v);
    setDone("");
  };

  const run = async (f: () => Promise<unknown>) => {
    setBusy(true);
    setActionError("");
    try {
      await f();
    } catch (err) {
      setActionError(String((err as Error)?.message ?? err));
    } finally {
      setBusy(false);
      notifyGitChanged();
    }
  };
  const askDiscard = async (path: string) => {
    setActionError("");
    try {
      setDiscard(await Git.PrepareDiscard(root, path));
    } catch (err) {
      setActionError(String((err as Error)?.message ?? err));
    }
  };

  const reason = status ? commitBlock(status, message, committing) : null;
  const commit = async () => {
    if (!status || commitBlock(status, message, committing)) return;
    setCommitting(true);
    setFailure(null);
    setDone("");
    try {
      const r = await Git.Commit(root, message);
      if (r.ok) {
        edit("");
        setDone(L.commitDone(r.hash, r.summary));
      } else setFailure({ error: r.error, hook: r.hookOutput });
    } catch (err) {
      setFailure({ error: String((err as Error)?.message ?? err), hook: "" });
    } finally {
      setCommitting(false);
      notifyGitChanged();
    }
  };

  // Up / Down move between the rows' main buttons.
  const onKeyDown = (e: React.KeyboardEvent) => {
    if (e.key !== "ArrowDown" && e.key !== "ArrowUp") return;
    const rows = Array.from(list.current?.querySelectorAll<HTMLElement>("[data-row]") ?? []);
    const i = rows.indexOf(document.activeElement as HTMLElement);
    if (i < 0) return;
    e.preventDefault();
    rows[Math.min(Math.max(i + (e.key === "ArrowDown" ? 1 : -1), 0), rows.length - 1)]?.focus();
  };

  if (!root) return <Empty>Select a folder in the sidebar to see its changes</Empty>;
  if (error && !status)
    return (
      <Empty>
        <p className="text-red-300">{error}</p>
        <button type="button" onClick={() => void refresh()} className="mt-2 rounded-md border border-line-strong px-2 py-1 hover:bg-white/8">
          {L.retry}
        </button>
      </Empty>
    );
  if (!status) return <Empty>{L.loading}</Empty>;
  if (status.gitMissing || (status.isRepo && status.error))
    return (
      <Empty>
        <p className="text-amber-300">{status.error}</p>
        <button type="button" onClick={() => void refresh()} className="mt-2 rounded-md border border-line-strong px-2 py-1 hover:bg-white/8">
          {L.retry}
        </button>
      </Empty>
    );
  if (!status.isRepo)
    return (
      <Empty>
        <p className="font-medium text-fg">{status.error || L.notRepo}</p>
        {!status.error && <p className="mt-1">{L.notRepoHint}</p>}
      </Empty>
    );

  const groups = groupChanges(status);
  const branch = status.detached ? L.detached(status.head) : status.branch || "HEAD";
  return (
    <div className="flex min-h-full flex-col text-xs" onKeyDown={onKeyDown}>
      <div className="flex items-center gap-1.5 border-b border-line px-3 py-2">
        <GitBranch className="size-3.5 shrink-0 text-muted-fg" strokeWidth={1.75} />
        <span className="min-w-0 truncate font-medium" title={branch}>
          {branch}
        </span>
        {status.ahead > 0 && (
          <span className="flex items-center text-muted-fg" title={`${status.ahead} commit(s) ahead of the upstream`}>
            <ArrowUp className="size-3" />
            {status.ahead}
          </span>
        )}
        {status.behind > 0 && (
          <span className="flex items-center text-muted-fg" title={`${status.behind} commit(s) behind the upstream`}>
            <ArrowDown className="size-3" />
            {status.behind}
          </span>
        )}
        <span className="ml-auto rounded-full bg-white/10 px-1.5 text-3xs tabular-nums" title="Files with changes">
          {totalChanges(status)}
        </span>
        <IconButton label={L.refresh} onClick={() => void refresh()}>
          <RefreshCw className="size-3.5" strokeWidth={1.75} />
        </IconButton>
      </div>

      <div className="space-y-1.5 border-b border-line p-3">
        <textarea
          aria-label="Commit message"
          rows={3}
          value={message}
          placeholder={L.messagePlaceholder}
          onChange={(e) => edit(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === "Enter" && (e.metaKey || e.ctrlKey)) {
              e.preventDefault();
              void commit();
            }
          }}
          className="w-full resize-y rounded-md border border-line-strong bg-bg px-2 py-1.5 text-xs outline-none focus:border-accent/60"
        />
        <button
          type="button"
          disabled={!!reason}
          aria-describedby="scm-reason"
          onClick={() => void commit()}
          className="w-full rounded-md bg-accent px-2 py-1.5 text-xs font-medium text-white hover:bg-accent/90 disabled:cursor-not-allowed disabled:opacity-40"
        >
          {committing ? L.working : L.commit}
        </button>
        <p id="scm-reason" className="min-h-4 text-3xs text-muted-fg">
          {reason ?? ""}
        </p>
        {!status.hasCommits && <p className="text-3xs text-muted-fg">{L.noCommits}</p>}
        {done && (
          <p role="status" className="text-3xs text-emerald-300">
            {done}
          </p>
        )}
        {failure && (
          <div role="alert" className="space-y-1">
            <p className="text-red-300">{failure.error}</p>
            {failure.hook && (
              <details open>
                <summary className="cursor-pointer text-3xs text-muted-fg">{L.hookOutput}</summary>
                <pre className="mt-1 max-h-40 overflow-auto whitespace-pre-wrap rounded bg-muted/50 p-2 font-mono text-3xs">{failure.hook}</pre>
              </details>
            )}
          </div>
        )}
      </div>

      {actionError && (
        <div role="alert" className="border-b border-red-500/30 bg-red-500/10 px-3 py-1.5 text-red-300">
          {actionError}
        </div>
      )}
      {status.truncated && <div className="border-b border-line px-3 py-1.5 text-3xs text-muted-fg">{L.truncated}</div>}

      <div ref={list} className="flex-1 overflow-y-auto pb-4">
        {groups.length === 0 && <p className="px-3 py-4 text-center text-muted-fg">{L.clean}</p>}
        {groups.map((g) => (
          <GroupView
            key={g.id}
            group={g}
            folded={folded.has(g.id)}
            busy={busy}
            onFold={() => setFolded((f) => (f.has(g.id) ? new Set([...f].filter((x) => x !== g.id)) : new Set(f).add(g.id)))}
            onBulk={() => void run(() => (g.id === "staged" ? Git.UnstageAll(root) : Git.Stage(root, g.items.map((c) => c.path))))}
            onOpenDiff={(c) => (g.id === "conflicted" ? onOpenFile(c.path) : onOpenDiff(c.path, g.id === "staged"))}
            onOpenFile={(c) => onOpenFile(c.path)}
            onStage={(c) => void run(() => Git.Stage(root, [c.path]))}
            onUnstage={(c) => void run(() => Git.Unstage(root, [c.path]))}
            onDiscard={(c) => void askDiscard(c.path)}
          />
        ))}
      </div>

      {discard && (
        <DiscardDialog
          facts={discard}
          onCancel={() => setDiscard(null)}
          onConfirm={async () => {
            await Git.Discard(root, discard.path, discard.token); // a failure shows in the dialog
            setDiscard(null);
            notifyGitChanged();
          }}
        />
      )}
    </div>
  );
}

function GroupView({
  group,
  folded,
  busy,
  onFold,
  onBulk,
  onOpenDiff,
  onOpenFile,
  onStage,
  onUnstage,
  onDiscard,
}: {
  group: Group;
  folded: boolean;
  busy: boolean;
  onFold: () => void;
  onBulk: () => void;
  onOpenDiff: (c: GitChange) => void;
  onOpenFile: (c: GitChange) => void;
  onStage: (c: GitChange) => void;
  onUnstage: (c: GitChange) => void;
  onDiscard: (c: GitChange) => void;
}) {
  const { id, label, items } = group;
  return (
    <section aria-label={label}>
      <div className="group/h flex items-center pr-1 hover:bg-white/5">
        <button type="button" aria-expanded={!folded} onClick={onFold} className="flex min-w-0 flex-1 items-center gap-1 px-2 py-1.5 text-left font-semibold uppercase tracking-wide text-muted-fg">
          {folded ? <ChevronRight className="size-3.5" /> : <ChevronDown className="size-3.5" />}
          <span className="truncate">{label}</span>
          <span className="ml-1 rounded-full bg-white/10 px-1.5 text-3xs font-normal normal-case tabular-nums">{items.length}</span>
        </button>
        {id !== "conflicted" && (
          <IconButton label={id === "staged" ? L.unstageAll : L.stageAll} onClick={busy ? () => {} : onBulk}>
            {id === "staged" ? <Minus className="size-3.5" strokeWidth={1.75} /> : <Plus className="size-3.5" strokeWidth={1.75} />}
          </IconButton>
        )}
      </div>
      {id === "conflicted" && !folded && <p className="px-3 pb-1 text-3xs text-muted-fg">{L.conflictsHelp}</p>}
      {!folded && (
        <ul>
          {items.map((c) => {
            const { name, dir } = splitPath(c.path);
            const from = c.origPath ? `${c.origPath} →` : "";
            return (
              <li key={`${id}:${c.path}`} className="group flex items-center hover:bg-white/5 focus-within:bg-white/5">
                <button
                  type="button"
                  data-row
                  onClick={() => onOpenDiff(c)}
                  title={`${from} ${c.path}`.trim()}
                  aria-label={`${name}, ${c.status}${dir ? `, in ${dir}` : ""}`}
                  className="flex min-w-0 flex-1 items-baseline gap-2 py-1 pl-6 pr-1 text-left"
                >
                  <span className="shrink-0 truncate">{name}</span>
                  <span className="min-w-0 truncate text-3xs text-muted-fg/70">{from ? `${from} ${dir}`.trim() : dir}</span>
                </button>
                <span className="hidden shrink-0 items-center group-hover:flex group-focus-within:flex">
                  {id !== "conflicted" && (
                    <IconButton label={`${L.openDiff}: ${c.path}`} onClick={() => onOpenDiff(c)}>
                      <FileDiff className="size-3.5" strokeWidth={1.75} />
                    </IconButton>
                  )}
                  <IconButton label={`${L.openFile}: ${c.path}`} onClick={() => onOpenFile(c)}>
                    <FileText className="size-3.5" strokeWidth={1.75} />
                  </IconButton>
                  {(id === "changes" || id === "untracked") && (
                    <IconButton label={`${L.discard}: ${c.path}`} onClick={() => onDiscard(c)}>
                      <Undo2 className="size-3.5" strokeWidth={1.75} />
                    </IconButton>
                  )}
                  {(id === "changes" || id === "untracked") && (
                    <IconButton label={`${L.stage}: ${c.path}`} onClick={() => onStage(c)}>
                      <Plus className="size-3.5" strokeWidth={1.75} />
                    </IconButton>
                  )}
                  {id === "staged" && (
                    <IconButton label={`${L.unstage}: ${c.path}`} onClick={() => onUnstage(c)}>
                      <Minus className="size-3.5" strokeWidth={1.75} />
                    </IconButton>
                  )}
                </span>
                <span className={`w-5 shrink-0 text-center font-mono text-2xs ${statusColor(c.status)}`} title={c.status}>
                  {statusLetter(c.status)}
                </span>
              </li>
            );
          })}
        </ul>
      )}
    </section>
  );
}

// What discarding will lose, asked before anything is touched. Cancel has the
// focus, Tab stays inside the dialog and Esc cancels.
function DiscardDialog({ facts, onCancel, onConfirm }: { facts: DiscardFacts; onCancel: () => void; onConfirm: () => Promise<void> }) {
  const box = useRef<HTMLDivElement>(null);
  const cancel = useRef<HTMLButtonElement>(null);
  const [error, setError] = useState("");
  const [working, setWorking] = useState(false);

  useEffect(() => {
    const before = document.activeElement as HTMLElement | null;
    cancel.current?.focus();
    return () => before?.focus?.();
  }, []);

  const onKeyDown = (e: React.KeyboardEvent) => {
    if (e.key === "Escape") {
      e.stopPropagation();
      onCancel();
    } else if (e.key === "Tab") {
      const els = Array.from(box.current?.querySelectorAll<HTMLElement>("button:not([disabled])") ?? []);
      if (!els.length) return;
      const i = els.indexOf(document.activeElement as HTMLElement);
      const next = e.shiftKey ? (i <= 0 ? els.length - 1 : i - 1) : i === els.length - 1 ? 0 : i + 1;
      e.preventDefault();
      els[next].focus();
    }
  };
  const go = async () => {
    setWorking(true);
    setError("");
    try {
      await onConfirm();
    } catch (err) {
      setError(String((err as Error)?.message ?? err));
      setWorking(false);
    }
  };
  const untracked = facts.status === "untracked";
  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/60 backdrop-blur-[2px]" onMouseDown={(e) => e.target === e.currentTarget && !working && onCancel()}>
      <div ref={box} role="alertdialog" aria-modal="true" aria-labelledby="scm-discard-title" aria-describedby="scm-discard-body" onKeyDown={onKeyDown} className="w-[420px] max-w-[92vw] rounded-xl border border-line-strong bg-card p-4 shadow-2xl">
        <h2 id="scm-discard-title" className="text-sm font-semibold">
          {L.discardTitle}
        </h2>
        <div id="scm-discard-body" className="mt-2 space-y-2 text-xs">
          <p className="break-all font-mono text-fg" title={facts.path}>
            {facts.path}
          </p>
          <p className="text-muted-fg">{facts.summary}</p>
          {!untracked && facts.status !== "deleted" && (
            <p className="font-mono">
              <span className="text-emerald-400">+{facts.added}</span> <span className="text-red-400">−{facts.deleted}</span>
              <span className="ml-2 text-muted-fg">lines</span>
            </p>
          )}
          {!untracked && <p className="text-amber-300">This cannot be undone.</p>}
          {error && (
            <p role="alert" className="text-red-300">
              {error}
            </p>
          )}
        </div>
        <div className="mt-4 flex justify-end gap-2">
          <button ref={cancel} type="button" onClick={onCancel} className="rounded-md border border-line-strong px-3 py-1.5 text-xs hover:bg-white/8">
            {L.cancel}
          </button>
          <button type="button" disabled={working} onClick={() => void go()} className="rounded-md bg-red-600 px-3 py-1.5 text-xs font-medium text-white hover:bg-red-500 disabled:opacity-50">
            {working ? L.working : untracked ? L.discardUntracked : L.discardGo}
          </button>
        </div>
      </div>
    </div>
  );
}

function Empty({ children }: { children: React.ReactNode }) {
  return <div className="flex h-full flex-col items-center justify-center px-4 text-center text-xs text-muted-fg">{children}</div>;
}
