import { useEffect, useState, type FormEvent } from "react";
import { Activity, Bot, FileText, FolderTree, GitCompare, LoaderCircle, PanelRight, Send } from "lucide-react";
import { addNote, ago, type Task } from "../api";
import { IconButton, ResizeHandle } from "./bits";
import { FileTree } from "./Files";

type Tab = "files" | "details" | "changes" | "activity";

const tabs: { id: Tab; label: string; icon: typeof FileText }[] = [
  { id: "files", label: "Files", icon: FolderTree },
  { id: "details", label: "Details", icon: FileText },
  { id: "changes", label: "Changes", icon: GitCompare },
  { id: "activity", label: "Activity", icon: Activity },
];

// The panel beside the work, after Orca's: icon tabs on top; the active
// folder's files, or the selected task's facts. Changes and Activity fill in
// with the task API (F3).
export function RightSidebar({
  width,
  onResize,
  task,
  projectId,
  onChanged,
  root,
  rootName,
  openFile,
  onOpenFile,
  onToggle,
}: {
  width: number;
  onResize: (e: React.PointerEvent<HTMLElement>) => void;
  task: Task | null;
  projectId: string;
  onChanged: () => void;
  root: string;
  rootName: string;
  openFile: string;
  onOpenFile: (path: string) => void;
  onToggle: () => void;
}) {
  const [tab, setTab] = useState<Tab>("files");
  // Opening a task shows its details; leaving it goes back to the files.
  const taskId = task?.id ?? "";
  useEffect(() => setTab(taskId ? "details" : "files"), [taskId]);
  return (
    <aside className="relative flex shrink-0 flex-col border-l border-line bg-card" style={{ width }}>
      <div className="drag flex h-[var(--titlebar-h)] shrink-0 items-center gap-1 border-b border-line px-2">
        {tabs.map(({ id, label, icon: Icon }) => (
          <IconButton key={id} label={label} active={tab === id} onClick={() => setTab(id)}>
            <Icon className="size-4" strokeWidth={1.75} />
          </IconButton>
        ))}
        <span className="ml-auto" />
        <IconButton label="Hide panel (⌥⌘B)" onClick={onToggle}>
          <PanelRight className="size-4" strokeWidth={1.75} />
        </IconButton>
      </div>
      <div className="flex-1 overflow-y-auto">
        {tab === "files" ? (
          root ? (
            <>
              <div className="truncate px-3 pt-2 text-xs font-semibold text-muted-fg/80" title={root}>
                {rootName}
              </div>
              <FileTree root={root} selected={openFile} onOpen={onOpenFile} />
            </>
          ) : (
            <Empty>Select a folder in the sidebar to browse its files</Empty>
          )
        ) : !task ? (
          <Empty>Select a task to see its details</Empty>
        ) : tab === "details" ? (
          <Details task={task} projectId={projectId} onChanged={onChanged} />
        ) : (
          <Empty>{tab === "changes" ? "The task's diff" : "The task's activity"} lands in a later phase</Empty>
        )}
      </div>
      <ResizeHandle side="right" onPointerDown={onResize} />
    </aside>
  );
}

function Empty({ children }: { children: React.ReactNode }) {
  return <div className="flex h-full items-center justify-center px-4 text-center text-xs text-muted-fg">{children}</div>;
}

// The selected task's agent side: who works it and how it went, what it may
// touch, and the conversation with it through notes.
function Details({ task, projectId, onChanged }: { task: Task; projectId: string; onChanged: () => void }) {
  const row = (label: string, value: React.ReactNode) =>
    value === undefined || value === null || value === "" ? null : (
      <div className="flex gap-2 text-2xs">
        <span className="w-20 shrink-0 text-muted-fg">{label}</span>
        <span className="min-w-0 break-words text-fg/90">{value}</span>
      </div>
    );
  return (
    <div className="space-y-5 p-4 text-[13px] select-text">
      <Section title="Agent">
        <div className="mb-1.5 flex items-center gap-2">
          <Bot className="size-4 text-accent-soft" strokeWidth={1.75} />
          <span className="font-mono text-xs">{task.model || "—"}</span>
        </div>
        {row("Status", task.status)}
        {row("Why this model", task.reason)}
        {row("Attempts", task.max_attempts ? `max ${task.max_attempts}` : undefined)}
        {row("CI", task.ci_status ? `${task.ci_status}${task.ci_attempts ? ` (${task.ci_attempts} retries)` : ""}` : undefined)}
        {row("Merged", task.merged_locally ? "locally" : undefined)}
        {row("Updated", ago(task.last_updated))}
        {task.pr_url &&
          row(
            "PR",
            <a href={task.pr_url} target="_blank" rel="noreferrer" className="break-all text-accent-soft hover:underline">
              {task.pr_url}
            </a>,
          )}
      </Section>
      <Section title="Files">
        {task.files.length ? (
          task.files.map((f) => (
            <div key={f} className="truncate font-mono text-2xs text-fg/80" title={f}>
              {f}
            </div>
          ))
        ) : (
          <None />
        )}
      </Section>
      <Section title="Depends on">
        {task.dependencies.length ? <div className="font-mono text-2xs text-fg/80">{task.dependencies.join(", ")}</div> : <None />}
      </Section>
      <Comments task={task} projectId={projectId} onChanged={onChanged} />
    </div>
  );
}

// The task's notes, and a box to add one: the agent's next attempt reads it.
function Comments({ task, projectId, onChanged }: { task: Task; projectId: string; onChanged: () => void }) {
  const [text, setText] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const comments = task.comments ?? [];
  const send = async (e: FormEvent) => {
    e.preventDefault();
    const note = text.trim();
    if (!note || !projectId) return;
    setBusy(true);
    setError("");
    try {
      await addNote(projectId, task.id, note);
      setText("");
      onChanged();
    } catch (err) {
      setError(String((err as Error)?.message ?? err));
    } finally {
      setBusy(false);
    }
  };
  return (
    <Section title={`Comments${comments.length ? ` (${comments.length})` : ""}`}>
      {comments.length === 0 && <None />}
      {comments.map((c, i) => (
        <div key={i} className="rounded-md border border-line bg-bg/60 p-2">
          <div className="mb-0.5 flex items-center gap-2 text-3xs text-muted-fg">
            <span className="font-medium text-fg/80">{c.author || "—"}</span>
            {c.kind && <span>{c.kind}</span>}
            <span className="ml-auto">{c.at ? ago(c.at) : ""}</span>
          </div>
          <div className="text-2xs whitespace-pre-wrap text-fg/90">{c.body ?? JSON.stringify(c)}</div>
        </div>
      ))}
      <form onSubmit={send} className="mt-2">
        <textarea
          value={text}
          onChange={(e) => setText(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === "Enter" && (e.metaKey || e.ctrlKey)) void send(e);
          }}
          rows={3}
          placeholder="A note for the agent: its next attempt reads it"
          className="block w-full resize-y rounded-md border border-line-strong bg-bg px-2 py-1.5 text-2xs outline-none placeholder:text-muted-fg/60 focus:border-accent/60"
        />
        <div className="mt-1.5 flex items-center gap-2">
          {error && <span className="min-w-0 flex-1 text-3xs text-red-400">{error}</span>}
          <button
            type="submit"
            disabled={busy || !text.trim()}
            className="ml-auto inline-flex items-center gap-1.5 rounded-md bg-accent px-2.5 py-1 text-2xs font-medium text-white hover:bg-accent/90 disabled:opacity-40"
          >
            {busy ? <LoaderCircle className="size-3 animate-spin" /> : <Send className="size-3" />} Add note
          </button>
        </div>
      </form>
    </Section>
  );
}

function Section({ title, children }: { title: string; children: React.ReactNode }) {
  return (
    <section>
      <h3 className="mb-1.5 text-xs font-semibold text-muted-fg/80">{title}</h3>
      <div className="space-y-1">{children}</div>
    </section>
  );
}

function None() {
  return <div className="text-2xs text-muted-fg/60">none</div>;
}
