import { useState } from "react";
import { Columns3, FlaskConical, GitFork, GitPullRequest, Layers, List, ListTodo, Map as PlanIcon, Search, ShieldCheck, Sparkles } from "lucide-react";
import { ago, canInitOrch, type Task, type Workspace } from "../api";
import { CARD_H, CARD_W, COLUMNS, drawing, filterTasks, kanban, phases, statusLabel } from "../board";
import { hostLabel, parseRoot } from "../hosts";
import { useT, type MessageKey } from "../i18n";
import type { ServerInfo } from "../servers";
import { StatusDot } from "./bits";
import { RunPanel } from "./RunPanel";
import { CIView, ReviewView } from "./Delivery";
import { TestsView } from "./TestsView";

type Tab = "list" | "kanban" | "phases" | "graph" | "ci" | "review" | "tests";

const tabs: { id: Tab; label: MessageKey; icon: typeof Columns3 }[] = [
  { id: "list", label: "tasks.view.list", icon: List },
  { id: "kanban", label: "tasks.view.kanban", icon: Columns3 },
  { id: "phases", label: "tasks.view.phases", icon: Layers },
  { id: "graph", label: "tasks.view.graph", icon: GitFork },
  { id: "ci", label: "tasks.view.ci", icon: GitPullRequest },
  { id: "review", label: "tasks.view.review", icon: ShieldCheck },
  { id: "tests", label: "tasks.view.tests", icon: FlaskConical },
];

const statusBorder: Record<string, string> = {
  "in-progress": "border-yellow-500/50",
  done: "border-emerald-500/40",
  blocked: "border-red-500/50",
  todo: "border-line-strong",
  backlog: "border-line",
};

// One folder's tasks, as the dashboard shows them: a kanban, the phases, the
// graph, with the run panel above (`orch run` of the project, on this Mac or
// on its server) and Plan (onPlan: a chat with an agent primed for orch's
// planning pipeline) in the header and in the empty state. A folder that is
// not an orch project offers to set orch up; one on a server its portfolio
// has not described yet says where its tasks come from.
export function Tasks({
  workspace,
  servers = [],
  selected,
  onSelect,
  onInit,
  onPlan,
  confirmRun,
  onConfirmHandled,
}: {
  workspace: Workspace | null;
  servers?: readonly ServerInfo[];
  selected: string;
  onSelect: (taskId: string) => void;
  onInit: (root: string) => void;
  onPlan?: (root: string) => void;
  confirmRun?: boolean; // the run panel asks to start a run (an Estimate's Run, arch 004 D9)
  onConfirmHandled?: () => void;
}) {
  const t = useT();
  const [tab, setTab] = useState<Tab>("list");
  if (!workspace) return <Empty title={t("tasks.no_folder.title")}>{t("tasks.no_folder.body")}</Empty>;
  const p = workspace.project;
  if (!p) {
    return (
      <Empty title={t("tasks.no_orch.title", { name: workspace.name })}>
        {canInitOrch(workspace) ? (
          <>
            <p>{t("tasks.no_orch.body")}</p>
            <button
              type="button"
              onClick={() => onInit(workspace.root)}
              className="mt-4 inline-flex items-center gap-2 rounded-md bg-accent px-4 py-2 text-sm font-medium text-white hover:bg-accent/90"
            >
              <Sparkles className="size-3.5" /> {t("tasks.set_up_here")}
            </button>
          </>
        ) : !workspace.reason && parseRoot(workspace.root).host !== "local" ? (
          <p>{t("remote.tasks.waiting", { name: workspace.name, server: hostLabel(parseRoot(workspace.root).host, servers) })}</p>
        ) : (
          <p className="font-mono text-2xs">{workspace.reason}</p>
        )}
      </Empty>
    );
  }

  const done = p.tasks.filter((x) => x.status === "done").length;
  const host = parseRoot(workspace.root).host;
  const root = workspace.root;
  return (
    <div className="flex h-full flex-col">
      <div className="flex shrink-0 items-center gap-3 border-b border-line px-5 py-2.5">
        <h2 className="text-sm font-semibold tracking-tight">{workspace.name}</h2>
        <span className="text-2xs text-muted-fg tabular-nums">
          {t("tasks.summary.done", { done, total: p.tasks.length })}
          {p.in_progress ? ` · ${t("tasks.summary.running", { count: p.in_progress })}` : ""}
          {p.blocked ? ` · ${t("tasks.summary.blocked", { count: p.blocked })}` : ""}
        </span>
        {onPlan && (
          <button
            type="button"
            onClick={() => onPlan(root)}
            title={t("tasks.plan.hint")}
            className="flex items-center gap-1.5 rounded-md border border-line-strong px-2.5 py-1 text-xs text-muted-fg hover:bg-white/5 hover:text-fg"
          >
            <PlanIcon className="size-3.5" strokeWidth={1.75} /> {t("tasks.plan")}
          </button>
        )}
        <div className="ml-auto flex rounded-md border border-line-strong bg-card p-0.5 text-xs">
          {tabs.map(({ id, label, icon: Icon }) => (
            <button
              key={id}
              type="button"
              onClick={() => setTab(id)}
              className={`flex items-center gap-1.5 rounded px-2.5 py-1 ${tab === id ? "bg-muted text-fg" : "text-muted-fg hover:text-fg"}`}
            >
              <Icon className="size-3.5" strokeWidth={1.75} /> {t(label)}
            </button>
          ))}
        </div>
      </div>
      <RunPanel root={root} server={p.server ?? host} running={p.in_progress > 0} confirmRun={confirmRun} onConfirmHandled={onConfirmHandled} />
      <div className="min-h-0 flex-1">
        {tab === "ci" ? (
          // The pipeline is the project's, with or without tasks.
          <CIView project={p} selected={selected} onSelect={onSelect} />
        ) : tab === "review" ? (
          <ReviewView project={p} />
        ) : tab === "tests" ? (
          <TestsView project={p} onSelect={onSelect} />
        ) : p.tasks.length === 0 ? (
          <Empty title={t("tasks.empty.title")}>
            <p>{t("tasks.empty.body")}</p>
            {onPlan && (
              <button
                type="button"
                onClick={() => onPlan(root)}
                className="mt-4 inline-flex items-center gap-2 rounded-md bg-accent px-4 py-2 text-sm font-medium text-white hover:bg-accent/90"
              >
                <PlanIcon className="size-3.5" /> {t("tasks.plan")}
              </button>
            )}
            <p className="mt-4 text-2xs text-muted-fg/80">{t("tasks.empty.cli")}</p>
          </Empty>
        ) : tab === "list" ? (
          <TaskTable tasks={p.tasks} selected={selected} onSelect={onSelect} />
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

// The main view: every task as a row, searchable, done ones on request.
function TaskTable({ tasks, selected, onSelect }: ViewProps) {
  const t = useT();
  const [query, setQuery] = useState("");
  const [showDone, setShowDone] = useState(false);
  const rows = filterTasks(tasks, query, showDone);
  const doneCount = tasks.filter((x) => x.status === "done").length;
  return (
    <div className="flex h-full flex-col">
      <div className="flex shrink-0 items-center gap-3 px-5 py-2.5">
        <label className="flex w-72 items-center gap-2 rounded-md border border-line-strong bg-card px-2 py-1 text-muted-fg focus-within:border-accent/60">
          <Search className="size-3.5 shrink-0" strokeWidth={1.75} />
          <input
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            placeholder={t("tasks.filter")}
            aria-label={t("tasks.filter")}
            className="min-w-0 flex-1 bg-transparent text-xs text-fg outline-none placeholder:text-muted-fg/60"
          />
        </label>
        <label className="flex items-center gap-1.5 text-xs text-muted-fg">
          <input type="checkbox" checked={showDone} onChange={(e) => setShowDone(e.target.checked)} className="accent-accent" />
          {t("tasks.show_done", { count: doneCount })}
        </label>
      </div>
      <div className="min-h-0 flex-1 overflow-y-auto px-5 pb-5">
        {rows.length === 0 ? (
          <p className="py-6 text-center text-sm text-muted-fg">{t("tasks.no_match")}</p>
        ) : (
          <table className="w-full border-separate border-spacing-0 text-[13px]">
            <thead className="sticky top-0 bg-bg text-left text-2xs text-muted-fg">
              <tr>
                {(["", "tasks.col.task", "tasks.col.title", "tasks.col.phase", "tasks.col.model", "tasks.col.depends", "tasks.col.updated"] as const).map((h) => (
                  <th key={h} className="border-b border-line px-2 py-1.5 font-medium">
                    {h && t(h)}
                  </th>
                ))}
              </tr>
            </thead>
            <tbody>
              {rows.map((x) => (
                <tr key={x.id} onClick={() => onSelect(x.id)} className={`cursor-pointer ${selected === x.id ? "bg-sidebar-accent" : "hover:bg-white/5"}`}>
                  <td className="w-6 border-b border-line px-2 py-1.5"><StatusDot status={x.status} /></td>
                  <td className="w-24 border-b border-line px-2 py-1.5 font-mono text-2xs text-muted-fg">{x.id}</td>
                  <td className="max-w-0 truncate border-b border-line px-2 py-1.5">{x.title}</td>
                  <td className="w-14 border-b border-line px-2 py-1.5 text-2xs tabular-nums text-muted-fg">{x.phase}</td>
                  <td className="w-36 truncate border-b border-line px-2 py-1.5 font-mono text-3xs text-muted-fg">{x.model}</td>
                  <td className="w-32 truncate border-b border-line px-2 py-1.5 font-mono text-3xs text-muted-fg">{x.dependencies.join(", ")}</td>
                  <td className="w-16 border-b border-line px-2 py-1.5 text-right text-2xs tabular-nums text-muted-fg/70">{ago(x.last_updated)}</td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
      </div>
    </div>
  );
}

function Kanban({ tasks, selected, onSelect }: ViewProps) {
  useT();
  const cols = kanban(tasks);
  return (
    <div className="flex h-full gap-3 overflow-x-auto p-4">
      {COLUMNS.map((c) => (
        // Columns share the width (flex-1 basis-0); min-w-52 keeps them
        // readable, and below 5 of them the board scrolls sideways.
        <section key={c.status} className="flex min-w-52 flex-1 basis-0 flex-col rounded-lg bg-card/60">
          <header className="flex items-center gap-2 px-3 py-2 text-xs font-semibold text-muted-fg">
            <StatusDot status={c.status} />
            {statusLabel(c.status)}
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
  const t = useT();
  return (
    <div className="h-full space-y-4 overflow-y-auto p-5">
      {phases(tasks).map((ph) => (
        <section key={ph.phase} className="rounded-lg border border-line">
          <header className="flex items-center gap-3 border-b border-line px-3 py-2">
            <Layers className="size-3.5 text-muted-fg" strokeWidth={1.75} />
            <span className="text-[13px] font-semibold">{t("tasks.phase", { phase: ph.phase })}</span>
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
            // A div, not a button: WebKit does not clip a button's text to its
            // box, so long titles spilled out of the card.
            <div
              key={t.id}
              role="button"
              tabIndex={0}
              onClick={() => onSelect(t.id)}
              onKeyDown={(e) => (e.key === "Enter" || e.key === " ") && onSelect(t.id)}
              title={t.title}
              className={`absolute flex cursor-pointer flex-col justify-center gap-0.5 overflow-hidden rounded-md border bg-card px-2.5 py-1.5 hover:border-accent/60 ${selected === t.id ? "border-accent" : statusBorder[t.status]}`}
              style={{ left: p.x, top: p.y, width: CARD_W, height: CARD_H }}
            >
              <span className="flex min-w-0 items-center gap-1.5 font-mono text-3xs text-muted-fg">
                <StatusDot status={t.status} />
                <span className="truncate">{t.id}</span>
              </span>
              <span className="line-clamp-2 text-xs leading-snug break-words">{t.title}</span>
            </div>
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
