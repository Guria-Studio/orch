import { lazy, Suspense, useEffect, useId, useState, type ComponentProps, type ReactNode } from "react";
import { CircleCheck, CircleX, Columns3, GitFork, GitMerge, Hourglass, Layers, List, ListTodo, Map as PlanIcon, Search, Sparkles, TriangleAlert } from "lucide-react";
import { ago, canInitOrch, type ProjectTasks, type Task, type TaskStatus, type Workspace } from "../api";
import { onceLoader } from "../chunkLoad";
import { COLUMNS, filterTasks, kanban, phases, statusLabel } from "../board";
import { errorText } from "../coded";
import { hostLabel, parseRoot } from "../hosts";
import { useT, type MessageKey } from "../i18n";
import { canAct, type ServerInfo } from "../servers";
import { awaitingCI, blockedLine, delivery, denials, type Delivery } from "../taskCard";
import { adviceLines, isSmall } from "../taskSize";
import { postJSON, replyMessage, taskBase } from "../taskApi";
import { refuseOffline, toast, toastError } from "../toasts";
import { fitColumns } from "../kanbanFit";
import { useWidth } from "../useWidth";
import { useFolds, type Fold } from "../viewFold";
import { decide, useDecision } from "../decision";
import { ModelName, StatusDot } from "./bits";
import { DecisionLine } from "./DecisionLine";
import { ErrorBoundary } from "./ErrorBoundary";
import { JudgeColumnSign, JudgeMark } from "./JudgeMark";
import { STATE } from "../stateColors";

// The graph is a canvas with its own gestures: a lazy chunk, off the main entry.
const TaskGraph = lazy(() => import("./graph/TaskGraph").then((m) => ({ default: m.TaskGraph })));
// Allow… opens only on a click on a card claude refused calls to: its own chunk too.
const AllowClaudeDialog = lazy(() => import("./AllowClaudeDialog").then((m) => ({ default: m.AllowClaudeDialog })));

// A refused task's notice, on the cards claude refused calls to: its own chunk.
const TaskRefusal = lazy(() => import("./perms/TaskRefusal"));

// The run panel, with its feed, its log parser and their messages, is a chunk
// of its own, loaded when a project's tasks first show. A rejected lazy()
// stays rejected, so a failed one swaps itself for a new one.
const loadRunPanel = onceLoader(() => import("./RunPanel"));
const runPanelLazy = () =>
  lazy(() =>
    loadRunPanel().then(
      (m) => ({ default: m.RunPanel }),
      (err: unknown) => {
        RunPanel = runPanelLazy();
        throw err;
      },
    ),
  );
let RunPanel = runPanelLazy();

// The ways of viewing a folder's tasks. Its CI, Review and Tests are the
// Quality page's (Quality.tsx).
type Tab = "list" | "kanban" | "phases" | "graph";

const tabs: { id: Tab; label: MessageKey; icon: typeof Columns3 }[] = [
  { id: "list", label: "tasks.view.list", icon: List },
  { id: "kanban", label: "tasks.view.kanban", icon: Columns3 },
  { id: "phases", label: "tasks.view.phases", icon: Layers },
  { id: "graph", label: "tasks.view.graph", icon: GitFork },
];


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
  onChanged,
}: {
  workspace: Workspace | null;
  servers?: readonly ServerInfo[];
  selected: string;
  onSelect: (taskId: string) => void;
  onInit: (root: string) => void;
  onPlan?: (root: string) => void;
  confirmRun?: boolean; // the run panel asks to start a run (an Estimate's Run, arch 004 D9)
  onConfirmHandled?: () => void;
  onChanged?: () => void; // a card's action changed a task: read the tasks again
}) {
  const t = useT();
  const [tab, setTab] = useState<Tab>("list");
  const [allowing, setAllowing] = useState<Task | null>(null);
  const [reveal, setReveal] = useState<string | null>(null); // the card the board is to show
  if (!workspace) return <Empty title={t("tasks.no_folder.title")}>{t("tasks.no_folder.body")}</Empty>;
  const p = workspace.project;
  if (!p) {
    // With its server gone nothing is known of the folder, orch or not.
    const at = parseRoot(workspace.root).host;
    const away = !canAct(workspace.root, { servers: [...servers] }).ok;
    return (
      <Empty title={away ? t("tasks.server_offline.title", { server: hostLabel(at, servers) }) : t("tasks.no_orch.title", { name: workspace.name })}>
        {away ? (
          <p>{t("remote.tasks.waiting", { name: workspace.name, server: hostLabel(at, servers) })}</p>
        ) : canInitOrch(workspace) ? (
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
  const unread = p.staleSince === ""; // nothing was ever read: nothing to count
  const summary = [
    unread ? "" : t("tasks.summary.done", { done, total: p.tasks.length }),
    p.in_progress ? t("tasks.summary.running", { count: p.in_progress }) : "",
    p.blocked ? t("tasks.summary.blocked", { count: p.blocked }) : "",
  ]
    .filter(Boolean)
    .join(" · ");
  // An action on a server's folder waits for its server (FR-33), as the task page's do.
  const guard = () => {
    const can = canAct(root, { servers: [...servers] });
    if (!can.ok) refuseOffline(can);
    return can.ok;
  };
  const actions: CardActions = {
    guard,
    changed: onChanged,
    unblock: async (task) => {
      if (!guard()) return;
      const url = taskBase(p, task.id);
      try {
        const reply = await decide(url, task, "unblocked", "", () => postJSON(`${url}/status`, { status: "todo", note: "", client: "desktop" }));
        toast("success", replyMessage(reply, t("tasks.steer.unblocked")));
        onChanged?.();
      } catch (err) {
        toastError(err, (error) => t("tasks.steer.send_failed", { error }));
      }
    },
    allow: (task) => {
      if (guard()) setAllowing(task);
    },
  };
  // The rules are written by now, so the card says so whatever the record does;
  // an orch older than the route has nowhere to put it.
  const recordAllowed = (url: string, task: Task, rules: string[]) =>
    decide(url, task, "allowed", rules.join("\n"), () =>
      postJSON(`${url}/allowed`, { rules, client: "desktop" }).catch((err) => {
        const { status } = err as { status?: number };
        if (status !== 404 && status !== 405) toastError(err, (error) => t("tasks.allow.unrecorded", { error }));
      }),
    ).then(() => onChanged?.());
  return (
    <div className="flex h-full flex-col">
      {/* One line where it fits; narrow, the counters take a line of their own. The buttons never give way. */}
      <div className="@container shrink-0 border-b border-line">
      <div className="flex flex-wrap items-center gap-x-3 gap-y-1 px-5 py-2.5 @max-[420px]:gap-x-1.5 @max-[420px]:px-2">
        <h2 title={workspace.name} className="min-w-0 truncate @max-[420px]:flex-1 text-sm font-semibold tracking-tight">{workspace.name}</h2>
        <span title={summary} className="min-w-0 flex-1 truncate text-2xs text-muted-fg tabular-nums @max-[420px]:order-last @max-[420px]:basis-full">
          {summary}
        </span>
        {onPlan && (
          <button
            type="button"
            onClick={() => onPlan(root)}
            title={t("tasks.plan.hint")}
            className="flex shrink-0 items-center gap-1.5 whitespace-nowrap rounded-md border border-line-strong px-2.5 py-1 text-xs text-muted-fg hover:bg-white/5 hover:text-fg @max-[420px]:px-1.5"
          >
            <PlanIcon className="size-3.5" strokeWidth={1.75} /> <span className="@max-[420px]:sr-only">{t("tasks.plan")}</span>
          </button>
        )}
        <div className="flex shrink-0 rounded-md border border-line-strong bg-card p-0.5 text-xs">
          {tabs.map(({ id, label, icon: Icon }) => (
            <button
              key={id}
              type="button"
              onClick={() => setTab(id)}
              title={t(label)}
              className={`flex shrink-0 items-center gap-1.5 whitespace-nowrap rounded px-2.5 py-1 @max-[640px]:px-1.5 ${tab === id ? "bg-muted text-fg" : "text-muted-fg hover:text-fg"}`}
            >
              <Icon className="size-3.5" strokeWidth={1.75} /> <span className="@max-[640px]:sr-only">{t(label)}</span>
            </button>
          ))}
        </div>
      </div>
      </div>
      {p.staleSince && <Stale since={p.staleSince} />}
      {/* A project's own: this view is kept when the project beside it changes, the panel (its output, state and questions) is not. */}
      <RunArea key={root} root={root} server={p.server ?? host} running={p.in_progress > 0} confirmRun={confirmRun} onConfirmHandled={onConfirmHandled} project={p} onOpenTask={onSelect} tasks={p.tasks} onBoardStale={onChanged} onShowTask={(id) => (setTab("kanban"), setReveal(id))} />
      <div className="min-h-0 flex-1">
        {p.tasks.length === 0 && unread ? (
          <p role="status" className="p-8 text-center text-sm text-muted-fg">{t("tasks.unread")}</p>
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
          <TaskTable project={p} tasks={p.tasks} selected={selected} onSelect={onSelect} />
        ) : tab === "kanban" ? (
          <Kanban project={p} tasks={p.tasks} selected={selected} onSelect={onSelect} actions={actions} reveal={reveal} onRevealed={() => setReveal(null)} />
        ) : tab === "phases" ? (
          <Phases tasks={p.tasks} selected={selected} onSelect={onSelect} />
        ) : (
          <Suspense fallback={null}>
            <TaskGraph project={p} tasks={p.tasks} selected={selected} onSelect={onSelect} />
          </Suspense>
        )}
      </div>
      {allowing && (
        <Suspense fallback={null}>
          <AllowClaudeDialog
            root={root}
            taskId={allowing.id}
            calls={denials(allowing)?.calls ?? []}
            onAllowed={(rules) => void recordAllowed(taskBase(p, allowing.id), allowing, rules)}
            onClose={() => setAllowing(null)}
          />
        </Suspense>
      )}
    </div>
  );
}

// What is shown is a copy: the line says how old, until a read succeeds.
function Stale({ since }: { since: string }) {
  const t = useT();
  const recent = Date.now() - Date.parse(since) < 60_000;
  return (
    <div className="@container shrink-0">
      <p role="status" className="border-b border-line bg-amber-500/10 px-5 py-1 text-2xs text-amber-300 @max-[420px]:px-2">
        {recent ? t("tasks.stale.now") : t("tasks.stale", { age: ago(since) })}
      </p>
    </div>
  );
}

// The run panel, and what holds its place while its chunk loads or after it
// failed to: the tasks below show and work either way.
function RunArea(props: ComponentProps<typeof RunPanel>) {
  const [, setRetries] = useState(0); // Retry renders this again, with the fresh lazy panel
  const t = useT();
  return (
    <ErrorBoundary
      fallback={(err, reset) => (
        <RunPlaceholder>
          <span role="alert">{t("remote.run.load_failed", { error: errorText(err) })}</span>
          <button type="button" onClick={() => (setRetries((n) => n + 1), reset())} className="ml-2 underline hover:text-fg">
            {t("common.retry")}
          </button>
        </RunPlaceholder>
      )}
    >
      <Suspense fallback={<RunPlaceholder busy>{t("common.loading")}</RunPlaceholder>}>
        <RunPanel {...props} />
      </Suspense>
    </ErrorBoundary>
  );
}

// Laid out as RunPanel is before a run (its header row, one line of feed), so
// the panel replaces it without moving the tasks.
function RunPlaceholder({ busy, children }: { busy?: boolean; children: ReactNode }) {
  const t = useT();
  return (
    <section aria-label={t("remote.run.title")} aria-busy={busy} className="shrink-0 border-b border-line px-5 py-2 text-xs">
      <h3 className="flex h-[22px] items-center font-medium">{t("remote.run.title")}</h3>
      <div className="mt-1.5 py-1 text-muted-fg">{children}</div>
    </section>
  );
}

type ViewProps = { tasks: Task[]; selected: string; onSelect: (id: string) => void };

// What a card's buttons do: the task page's Unblock, and Allow… (the dialog).
type CardActions = { unblock: (task: Task) => Promise<void>; allow: (task: Task) => void; guard: () => boolean; changed?: () => void };

const DELIVERY: Record<Delivery, { label: MessageKey; icon: typeof Hourglass; className: string }> = {
  ci_pending: { label: "tasks.card.ci_pending", icon: Hourglass, className: `${STATE.ci.border} ${STATE.ci.text}` },
  ci_failure: { label: "tasks.card.ci_failure", icon: CircleX, className: "border-red-500/40 text-red-300" },
  ci_success: { label: "tasks.card.ci_success", icon: CircleCheck, className: "border-emerald-500/30 text-emerald-300/90" },
  merged_locally: { label: "tasks.card.merged_locally", icon: GitMerge, className: "border-emerald-500/30 text-emerald-300/90" },
};

const chip = "inline-flex max-w-full shrink-0 overflow-hidden items-center gap-1 rounded-full border px-1.5 py-px text-3xs whitespace-nowrap";

// The task's state beyond its column, as chips: its PR's CI (or its merge
// here), the calls its CLI refused, its size and its advice, with what was
// refused or advised on hover.
function StateChips({ task, noDenied }: { task: Task; noDenied?: boolean }) {
  const t = useT();
  const d = delivery(task);
  const den = noDenied ? null : denials(task);
  const small = isSmall(task);
  const advice = adviceLines(task);
  if (!d && !den && !small && !advice.length) return null;
  const D = d ? DELIVERY[d] : null;
  return (
    <>
      {D && (
        <span className={`${chip} ${D.className}`} title={task.pr_url || undefined}>
          <D.icon className="size-3" strokeWidth={1.75} /> {t(D.label)}
        </span>
      )}
      {den && <DeniedChip task={task} />}
      {small && <span className={`${chip} border-line-strong text-muted-fg`}>{t("tasks.size.small")}</span>}
      {advice.length > 0 && (
        <span className={`${chip} border-amber-500/40 text-amber-300`} title={advice.join("\n")}>
          <TriangleAlert className="size-3" strokeWidth={1.75} /> {t("tasks.advice.chip")}
          <span className="sr-only">{advice.join(" ")}</span>
        </span>
      )}
    </>
  );
}

// The mark on a task whose CLI refused calls, with what on hover.
function DeniedChip({ task }: { task: Task }) {
  const t = useT();
  const den = denials(task);
  if (!den) return null;
  return (
    // Not the other chips' one line: a narrow card takes it in two, whole.
    <span className="inline-flex max-w-full items-center gap-1 rounded-lg border border-amber-500/40 px-1.5 py-px text-3xs text-amber-300" title={t("tasks.card.denied.hint", { backend: den.backend, count: den.calls.length, calls: den.calls.join(" · ") })}>
      <TriangleAlert className="size-3 shrink-0" strokeWidth={1.75} /> <span className="min-w-0">{t("tasks.card.denied")}</span>
    </span>
  );
}

// A kanban card, compact: id and model on one line, the title in two at
// most, why it is blocked in one (all of it on hover), then the chips and the
// actions that fix what they show — Unblock for a blocked task, Allow… for
// calls claude refused. A done task still waiting on its PR's CI keeps a
// border that does not read as done. A revealed one has the one outline of a
// selected card, ringed.
function TaskCard({ task, project, selected, revealed, onSelect, actions }: { task: Task; project: ProjectTasks; selected: boolean; revealed: boolean; onSelect: (id: string) => void; actions: CardActions }) {
  const t = useT();
  const decision = useDecision(taskBase(project, task.id), task);
  const blocked = decision ? null : blockedLine(task);
  const den = denials(task);
  const [busy, setBusy] = useState(false);
  const border = selected || revealed ? "border-accent" : awaitingCI(task) ? `border-dashed ${STATE.ci.border}` : STATE[task.status]?.border;
  const unblock = async () => {
    setBusy(true);
    await actions.unblock(task);
    setBusy(false);
  };
  const btn = "h-5 rounded border border-line-strong px-1.5 text-3xs hover:bg-muted disabled:opacity-40";
  const chips = delivery(task) || isSmall(task) || adviceLines(task).length > 0;
  return (
    <div data-task-card={task.id} className={`rounded-md border bg-bg hover:border-accent/60 ${border} ${revealed ? "ring-2 ring-inset ring-accent" : ""}`}>
      <button type="button" onClick={() => onSelect(task.id)} className="block w-full px-2 py-1.5 text-left">
        {/* The time floats, so it stays on the id's line; the model sits between
            them when it fits and otherwise takes the line below. */}
        <div className="flow-root font-mono text-3xs text-muted-fg">
          <span className="float-right ml-2">{ago(task.last_updated)}</span>
          {task.status === "in-progress" && <span className="mr-2 inline-block"><StatusDot status={task.status} named /></span>}
          <span className="mr-2 inline-block">{task.id}</span>
          {task.model && <span className="inline-block max-w-full align-top"><ModelName task={task} /></span>}
        </div>
        <div title={task.title} className="mt-0.5 line-clamp-2 text-xs leading-snug">
          {task.title}
        </div>
        {blocked && (
          <div title={blocked.full} className="mt-1 truncate text-2xs text-red-300/90">
            {blocked.line}
          </div>
        )}
        {decision && <DecisionLine task={task} decision={decision} project={project} layout="card" />}
      </button>
      {den && (
        <div className="px-2 pb-1.5 text-2xs">
          <Suspense fallback={<DeniedChip task={task} />}>
            <TaskRefusal
              compact
              project={project}
              task={task}
              guard={actions.guard}
              onChanged={actions.changed}
              chip={<DeniedChip task={task} />}
              fallback={
                <div className="flex flex-wrap items-center gap-1">
                  <DeniedChip task={task} />
                  {den.canAllow && (
                    <button type="button" onClick={() => actions.allow(task)} className={`${btn} border-amber-500/40 text-amber-300`}>
                      {t("tasks.card.allow")}
                    </button>
                  )}
                </div>
              }
            />
          </Suspense>
        </div>
      )}
      <JudgeMark taskId={task.id} project={project} onOpen={onSelect} />
      {(chips || task.status === "blocked") && (
        // A click beside the buttons opens the task, as the card above does.
        <div className="flex flex-wrap items-center gap-1 px-2 pb-1.5" onClick={(e) => (e.target as Element).closest("button") || onSelect(task.id)}>
          <StateChips task={task} noDenied />
          {task.status === "blocked" && (
            <button type="button" disabled={busy} onClick={() => void unblock()} className={`${btn} ml-auto`}>
              {t("tasks.steer.unblock")}
            </button>
          )}
        </div>
      )}
    </div>
  );
}

// The list's columns that give their room to the title when it is narrow.
const SECONDARY: Record<string, string> = {
  "tasks.col.phase": "@max-[760px]:hidden",
  "tasks.col.model": "@max-[760px]:hidden",
  "tasks.col.depends": "@max-[760px]:hidden",
  "tasks.col.updated": "@max-[420px]:hidden",
};

// The main view: every task as a row, searchable, done ones on request.
function TaskTable({ project, tasks, selected, onSelect }: ViewProps & { project: ProjectTasks }) {
  const t = useT();
  const [query, setQuery] = useState("");
  const [showDone, setShowDone] = useState(false);
  const rows = filterTasks(tasks, query, showDone);
  const doneCount = tasks.filter((x) => x.status === "done").length;
  return (
    // Narrow, the columns that only describe give way, so the title keeps the room.
    <div className="@container flex h-full flex-col">
      <div className="flex shrink-0 flex-wrap items-center gap-x-3 gap-y-1 px-5 py-2.5">
        <label className="flex min-w-48 max-w-72 flex-1 items-center gap-2 rounded-md border border-line-strong bg-card px-2 py-1 text-muted-fg focus-within:border-accent">
          <Search className="size-3.5 shrink-0" strokeWidth={1.75} />
          <input
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            placeholder={t("tasks.filter")}
            aria-label={t("tasks.filter")}
            className="min-w-0 flex-1 bg-transparent text-xs text-fg outline-none placeholder:text-muted-fg/70"
          />
        </label>
        <label className="flex shrink-0 items-center gap-1.5 whitespace-nowrap text-xs text-muted-fg">
          <input type="checkbox" checked={showDone} onChange={(e) => setShowDone(e.target.checked)} className="accent-accent" />
          {t("tasks.show_done", { count: doneCount })}
        </label>
      </div>
      <div className="min-h-0 flex-1 overflow-y-auto px-5 pb-5 @max-[420px]:px-2">
        {rows.length === 0 ? (
          <p className="py-6 text-center text-sm text-muted-fg">{t("tasks.no_match")}</p>
        ) : (
          <table className="w-full border-separate border-spacing-0 text-[13px]">
            <thead className="sticky top-0 bg-bg text-left text-2xs text-muted-fg">
              <tr>
                {(["", "tasks.col.task", "tasks.col.title", "tasks.col.phase", "tasks.col.model", "tasks.col.depends", "tasks.col.updated"] as const).map((h) => (
                  <th key={h} className={`whitespace-nowrap border-b border-line px-2 py-1.5 font-medium ${SECONDARY[h] ?? ""}`}>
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
                  <td className="max-w-0 border-b border-line px-2 py-1.5">
                    {/* The keyboard's way in, as a card's: a native button, so Enter and Space press it; the row takes the click. */}
                    <button type="button" title={x.title} className="-mx-1 block w-[calc(100%+0.5rem)] cursor-pointer truncate px-1 text-left focus-visible:-outline-offset-2">{x.title}</button>
                    <div className="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-0.5 overflow-hidden empty:hidden">
                      <StateChips task={x} />
                      <BlockedHint task={x} project={project} />
                    </div>
                  </td>
                  <td className="w-14 border-b border-line px-2 py-1.5 text-2xs tabular-nums text-muted-fg @max-[760px]:hidden">{x.phase}</td>
                  <td className="w-36 border-b border-line px-2 py-1.5 font-mono text-3xs text-muted-fg @max-[760px]:hidden">
                    {x.model && <ModelName task={x} className="max-w-32" />}
                  </td>
                  <td className="w-32 truncate border-b border-line px-2 py-1.5 font-mono text-3xs text-muted-fg @max-[760px]:hidden">{x.dependencies.join(", ")}</td>
                  <td className="w-16 whitespace-nowrap border-b border-line px-2 py-1.5 text-right text-2xs tabular-nums text-muted-fg/70 @max-[420px]:hidden">{ago(x.last_updated)}</td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
      </div>
    </div>
  );
}

// The list's one line of why a blocked task is blocked, all of it on hover.
// A person's decision takes its place, until the task's next outcome.
function BlockedHint({ task, project }: { task: Task; project: ProjectTasks }) {
  const decision = useDecision(taskBase(project, task.id), task);
  if (decision) return <DecisionLine task={task} decision={decision} project={project} layout="row" />;
  const b = blockedLine(task);
  return b ? (
    <span title={b.full} className="min-w-0 truncate text-2xs text-red-300/90">
      {b.line}
    </span>
  ) : null;
}

// All five columns, always in view and never scrolled sideways: the open ones
// share the width, and those that do not fit fold by themselves (fitColumns).
// Cards waiting for their checks lead their column, and its folded strip says
// there are some. reveal opens its card's column, for now and unsaved, puts
// the keyboard on the card and rings it. The ring goes with the next card
// selected or the next thing done on the board; the column stays open until
// folded, so nothing moves under the pointer.
function Kanban({ project, tasks, selected, onSelect, actions, reveal, onRevealed }: ViewProps & { project: ProjectTasks; actions: CardActions; reveal: string | null; onRevealed: () => void }) {
  const cols = kanban(tasks);
  cols.done.sort((a, b) => Number(awaitingCI(b)) - Number(awaitingCI(a)));
  const waiting = (status: TaskStatus) => cols[status].filter(awaitingCI).length;
  const [choices, choose] = useFolds(COLUMNS.map((c) => `column:${c.status}`));
  const [measure, width] = useWidth();
  const [board, setBoard] = useState<HTMLDivElement | null>(null);
  const [last, setLast] = useState<TaskStatus>(); // the column asked for last
  const [shown, setShown] = useState<{ id: string; status: TaskStatus }>();
  const [ringed, setRinged] = useState<string>();
  // A card opened from outside the board. Before the reveal below, which a
  // board mounting for it must not undo.
  useEffect(() => setRinged(undefined), [selected]);
  useEffect(() => {
    if (!reveal) return;
    const task = tasks.find((x) => x.id === reveal);
    if (task) {
      setShown({ id: task.id, status: task.status });
      setRinged(task.id);
      setLast(task.status);
    }
    onRevealed();
  }, [reveal]); // eslint-disable-line react-hooks/exhaustive-deps
  useEffect(() => {
    if (!shown || !board) return;
    const button = [...board.querySelectorAll("[data-task-card]")].find((c) => c.getAttribute("data-task-card") === shown.id)?.querySelector("button");
    button?.scrollIntoView?.({ block: "nearest" });
    button?.focus();
  }, [shown, board]);
  const folded = fitColumns(
    width,
    COLUMNS.map(({ status }) => ({ status, count: cols[status].length, choice: shown?.status === status ? "open" : choices[`column:${status}`], waiting: waiting(status) > 0 })),
    last,
  );
  const fold = (status: TaskStatus, to: Fold) => {
    if (to === "open") setLast(status);
    if (shown?.status === status) setShown(undefined);
    choose(`column:${status}`, to);
  };
  return (
    <div
      ref={(el) => (measure(el), setBoard(el))}
      onClickCapture={() => setRinged(undefined)}
      onFocusCapture={(e) => e.target.closest("[data-task-card]")?.getAttribute("data-task-card") !== ringed && setRinged(undefined)}
      className="flex h-full gap-1.5 overflow-hidden p-2"
    >
      {COLUMNS.map(({ status }) => (
        <Column key={status} status={status} count={cols[status].length} waiting={waiting(status)} folded={folded.has(status)} choose={(to) => fold(status, to)} sign={(id) => <JudgeColumnSign id={id} tasks={cols[status]} project={project} />}>
          {cols[status].map((x) => (
            <TaskCard key={x.id} task={x} project={project} selected={selected === x.id} revealed={ringed === x.id} onSelect={onSelect} actions={actions} />
          ))}
        </Column>
      ))}
    </div>
  );
}

// One column, its header the button that folds and unfolds it.
function Column({ status, count, waiting, folded, choose, sign, children }: { status: TaskStatus; count: number; waiting: number; folded: boolean; choose: (fold: Fold) => void; sign: (id: string) => ReactNode; children: ReactNode }) {
  const t = useT();
  const name = statusLabel(status);
  const signId = useId();
  const waitId = useId();
  const waits = folded && waiting > 0 ? t("tasks.run.waiting_ci", { count: waiting }) : "";
  return (
    <section data-column={status} className={`flex flex-col rounded-lg bg-card/60 ${folded ? "w-8 shrink-0" : "min-w-0 flex-1 basis-0"}`}>
      <h3 className={folded ? "flex min-h-0 flex-1" : "shrink-0"}>
        <button
          type="button"
          aria-expanded={!folded}
          aria-label={t("tasks.board.column", { name, count })}
          aria-describedby={folded ? (waits ? `${signId} ${waitId}` : signId) : undefined}
          onClick={() => choose(folded ? "open" : "folded")}
          className={`flex rounded-lg text-xs font-semibold text-muted-fg hover:bg-white/5 hover:text-fg ${folded ? "w-full flex-col items-center gap-2 py-2" : "w-full items-center gap-2 px-3 py-2"}`}
        >
          <StatusDot status={status} />
          <span className={folded ? "[writing-mode:vertical-rl]" : "truncate"}>{name}</span>
          <span className={`tabular-nums text-muted-fg/70 ${folded ? "" : "ml-auto"}`}>{count}</span>
          {waits && (
            <span id={waitId} title={waits} className="text-sky-300">
              <Hourglass className="size-3.5" strokeWidth={1.75} aria-hidden />
              <span className="sr-only">{waits}</span>
            </span>
          )}
          {folded && sign(signId)}
        </button>
      </h3>
      {!folded && (
        <div className="min-h-0 flex-1 space-y-1.5 overflow-y-auto px-1.5 pb-1.5">
          {count === 0 ? <p className="px-1.5 py-2 text-2xs text-muted-fg">{t("tasks.board.empty")}</p> : children}
        </div>
      )}
    </section>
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

export function Empty({ title, children }: { title: string; children: React.ReactNode }) {
  return (
    <div className="flex h-full items-center justify-center p-8">
      <div className="max-w-sm text-center text-sm text-muted-fg">
        <ListTodo className="mx-auto mb-3 size-8 text-muted-fg/70" strokeWidth={1.5} />
        <h2 className="mb-2 text-base font-semibold text-fg">{title}</h2>
        {children}
      </div>
    </div>
  );
}
