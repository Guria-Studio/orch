import { useState } from "react";
import { Columns3, GitFork, Layers, ListTodo, Sparkles } from "lucide-react";
import { ago, canInitOrch, type Task, type Workspace } from "../api";
import { CARD_H, CARD_W, COLUMNS, drawing, kanban, phases } from "../board";
import { StatusDot } from "./bits";

type Tab = "kanban" | "phases" | "graph";

const tabs: { id: Tab; label: string; icon: typeof Columns3 }[] = [
  { id: "kanban", label: "Kanban", icon: Columns3 },
  { id: "phases", label: "Phases", icon: Layers },
  { id: "graph", label: "Graph", icon: GitFork },
];

const statusBorder: Record<string, string> = {
  "in-progress": "border-yellow-500/50",
  done: "border-emerald-500/40",
  blocked: "border-red-500/50",
  todo: "border-line-strong",
  backlog: "border-line",
};

// One folder's tasks, as the dashboard shows them: a kanban, the phases, the
// graph. A folder that is not an orch project offers to set orch up.
export function Tasks({ workspace, selected, onSelect, onInit }: { workspace: Workspace | null; selected: string; onSelect: (taskId: string) => void; onInit: (root: string) => void }) {
  const [tab, setTab] = useState<Tab>("kanban");
  if (!workspace) return <Empty title="No folder selected">Pick a folder in the sidebar to see its tasks.</Empty>;
  const p = workspace.project;
  if (!p) {
    return (
      <Empty title={`${workspace.name} has no orch tasks`}>
        {canInitOrch(workspace) ? (
          <>
            <p>Set orch up here to plan the work as tasks and run agents on them.</p>
            <button
              type="button"
              onClick={() => onInit(workspace.root)}
              className="mt-4 inline-flex items-center gap-2 rounded-md bg-accent px-4 py-2 text-sm font-medium text-white hover:bg-accent/90"
            >
              <Sparkles className="size-3.5" /> Set up orch here
            </button>
          </>
        ) : (
          <p className="font-mono text-2xs">{workspace.reason}</p>
        )}
      </Empty>
    );
  }

  const done = p.tasks.filter((t) => t.status === "done").length;
  return (
    <div className="flex h-full flex-col">
      <div className="flex shrink-0 items-center gap-3 border-b border-line px-5 py-2.5">
        <h2 className="text-sm font-semibold tracking-tight">{workspace.name}</h2>
        <span className="text-2xs text-muted-fg tabular-nums">
          {done}/{p.tasks.length} done
          {p.in_progress ? ` · ${p.in_progress} running` : ""}
          {p.blocked ? ` · ${p.blocked} blocked` : ""}
        </span>
        <div className="ml-auto flex rounded-md border border-line-strong bg-card p-0.5 text-xs">
          {tabs.map(({ id, label, icon: Icon }) => (
            <button
              key={id}
              type="button"
              onClick={() => setTab(id)}
              className={`flex items-center gap-1.5 rounded px-2.5 py-1 ${tab === id ? "bg-muted text-fg" : "text-muted-fg hover:text-fg"}`}
            >
              <Icon className="size-3.5" strokeWidth={1.75} /> {label}
            </button>
          ))}
        </div>
      </div>
      <div className="min-h-0 flex-1">
        {p.tasks.length === 0 ? (
          <Empty title="No tasks yet">Plan the work with `orch start` or write specs and run `orch atomize`.</Empty>
        ) : tab === "kanban" ? (
          <Kanban tasks={p.tasks} selected={selected} onSelect={onSelect} />
        ) : tab === "phases" ? (
          <Phases tasks={p.tasks} selected={selected} onSelect={onSelect} />
        ) : (
          <Graph tasks={p.tasks} selected={selected} onSelect={onSelect} />
        )}
      </div>
    </div>
  );
}

type ViewProps = { tasks: Task[]; selected: string; onSelect: (id: string) => void };

function Kanban({ tasks, selected, onSelect }: ViewProps) {
  const cols = kanban(tasks);
  return (
    <div className="flex h-full gap-3 overflow-x-auto p-4">
      {COLUMNS.map((c) => (
        <section key={c.status} className="flex w-64 shrink-0 flex-col rounded-lg bg-card/60">
          <header className="flex items-center gap-2 px-3 py-2 text-xs font-semibold text-muted-fg">
            <StatusDot status={c.status} />
            {c.label}
            <span className="ml-auto tabular-nums text-muted-fg/70">{cols[c.status].length}</span>
          </header>
          <div className="min-h-0 flex-1 space-y-2 overflow-y-auto px-2 pb-2">
            {cols[c.status].map((t) => (
              <button
                key={t.id}
                type="button"
                onClick={() => onSelect(t.id)}
                className={`block w-full rounded-md border bg-bg p-2.5 text-left hover:border-accent/60 ${selected === t.id ? "border-accent" : statusBorder[t.status]}`}
              >
                <div className="mb-1 flex items-center gap-2 font-mono text-3xs text-muted-fg">
                  {t.id}
                  <span className="ml-auto">{ago(t.last_updated)}</span>
                </div>
                <div className="text-[13px] leading-snug">{t.title}</div>
                {t.model && <div className="mt-1.5 truncate font-mono text-3xs text-muted-fg">{t.model}</div>}
              </button>
            ))}
          </div>
        </section>
      ))}
    </div>
  );
}

function Phases({ tasks, selected, onSelect }: ViewProps) {
  return (
    <div className="h-full space-y-4 overflow-y-auto p-5">
      {phases(tasks).map((ph) => (
        <section key={ph.phase} className="rounded-lg border border-line">
          <header className="flex items-center gap-3 border-b border-line px-3 py-2">
            <Layers className="size-3.5 text-muted-fg" strokeWidth={1.75} />
            <span className="text-[13px] font-semibold">Phase {ph.phase}</span>
            <div className="h-1.5 w-32 overflow-hidden rounded-full bg-muted">
              <div className="h-full bg-emerald-500" style={{ width: `${(ph.done / ph.tasks.length) * 100}%` }} />
            </div>
            <span className="text-2xs tabular-nums text-muted-fg">
              {ph.done}/{ph.tasks.length}
            </span>
          </header>
          <ul className="divide-y divide-line">
            {ph.tasks.map((t) => (
              <li key={t.id}>
                <button
                  type="button"
                  onClick={() => onSelect(t.id)}
                  className={`flex w-full items-center gap-3 px-3 py-1.5 text-left ${selected === t.id ? "bg-sidebar-accent" : "hover:bg-white/5"}`}
                >
                  <StatusDot status={t.status} />
                  <span className="w-20 shrink-0 font-mono text-2xs text-muted-fg">{t.id}</span>
                  <span className="truncate text-[13px]">{t.title}</span>
                  {t.dependencies.length > 0 && <span className="ml-auto shrink-0 font-mono text-3xs text-muted-fg/70">← {t.dependencies.join(", ")}</span>}
                </button>
              </li>
            ))}
          </ul>
        </section>
      ))}
    </div>
  );
}

function Graph({ tasks, selected, onSelect }: ViewProps) {
  const d = drawing(tasks);
  return (
    <div className="h-full overflow-auto p-6">
      <div className="relative" style={{ width: d.width, height: d.height }}>
        <svg width={d.width} height={d.height} className="absolute inset-0 overflow-visible" aria-hidden>
          {d.edges.map((e) => (
            <path
              key={`${e.source}>${e.target}`}
              d={e.d}
              fill="none"
              strokeWidth={1.5}
              className={selected === e.source || selected === e.target ? "stroke-accent" : "stroke-white/20"}
            />
          ))}
        </svg>
        {tasks.map((t) => {
          const p = d.pos.get(t.id);
          if (!p) return null;
          return (
            <button
              key={t.id}
              type="button"
              onClick={() => onSelect(t.id)}
              title={t.title}
              className={`absolute flex flex-col justify-center rounded-md border bg-card px-2.5 text-left hover:border-accent/60 ${selected === t.id ? "border-accent" : statusBorder[t.status]}`}
              style={{ left: p.x, top: p.y, width: CARD_W, height: CARD_H }}
            >
              <span className="flex items-center gap-1.5 font-mono text-3xs text-muted-fg">
                <StatusDot status={t.status} /> {t.id}
              </span>
              <span className="truncate text-xs">{t.title}</span>
            </button>
          );
        })}
      </div>
    </div>
  );
}

function Empty({ title, children }: { title: string; children: React.ReactNode }) {
  return (
    <div className="flex h-full items-center justify-center p-8">
      <div className="max-w-sm text-center text-sm text-muted-fg">
        <ListTodo className="mx-auto mb-3 size-8 text-muted-fg/50" strokeWidth={1.5} />
        <h2 className="mb-2 text-base font-semibold text-fg">{title}</h2>
        {children}
      </div>
    </div>
  );
}
