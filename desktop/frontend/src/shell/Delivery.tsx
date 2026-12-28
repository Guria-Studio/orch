import { useEffect, useMemo, useState } from "react";
import { AlertTriangle, ChevronRight, GitPullRequest } from "lucide-react";
import { Browser } from "@wailsio/runtime";
import { projectBase, type ProjectRef, type ProjectTasks, type Task } from "../api";
import { CARD_H, CARD_W } from "../board";
import { fixedRate, jobGraph, maxRetries, pipelineStages, prLabel, prTasks, type CiResponse, type CiWorkflow, type Metrics, type MetricsRow, type Stage } from "../delivery";
import { ciGraphKey } from "../graphViews";
import { fmt, useT, type MessageKey } from "../i18n";
import { errorText } from "../taskApi";
import { StatusDot } from "./bits";
import type { CanvasNode } from "./graph/canvasApi";
import { GraphCanvas } from "./graph/GraphCanvas";
import { STATE as STATE_COLOR } from "../stateColors";

// The Tasks tab's two views of what happens after the agent: CI (the pipeline
// as the project set it up, each workflow's jobs as a graph, the pull requests
// under review, the merge queue) and Review (how the agents' work has held up
// against the local verify, its reviewer and CI).

// One of the project's dashboard reads, re-read every `every` ms; a failed
// read keeps what the view had and says why.
function useProjectJSON<T>(project: ProjectRef, path: string, every: number): { data: T | null; error: string } {
  const base = projectBase(project); // /r/<sid>/p/<id> for a project on a server
  const [state, setState] = useState<{ data: T | null; error: string }>({ data: null, error: "" });
  useEffect(() => {
    let live = true;
    setState({ data: null, error: "" });
    const read = async () => {
      try {
        const res = await fetch(`${base}/api/${path}`);
        const text = await res.text();
        if (!live) return;
        if (res.ok) return setState({ data: JSON.parse(text) as T, error: "" });
        let detail = text;
        try {
          detail = (JSON.parse(text) as { detail?: string }).detail || text;
        } catch {
          // not JSON: the text is the detail
        }
        setState((s) => ({ ...s, error: detail || String(res.status) }));
      } catch (err) {
        if (live) setState((s) => ({ ...s, error: errorText(err) }));
      }
    };
    void read();
    const timer = window.setInterval(read, every);
    return () => {
      live = false;
      window.clearInterval(timer);
    };
  }, [base, path, every]);
  return state;
}

const h3 = "mb-2 text-xs font-medium text-muted-fg";
const note = "text-xs text-muted-fg";

function Status({ loading, error, failed }: { loading: MessageKey; error: string; failed: MessageKey }) {
  const t = useT();
  return <p className={`p-6 text-center text-sm ${error ? "text-red-300" : "text-muted-fg"}`}>{error ? t(failed, { error }) : t(loading)}</p>;
}

// ---- CI ----

const STATE: Record<Stage["state"], string> = {
  on: "border-emerald-500/40 text-emerald-400",
  off: "border-line-strong text-muted-fg",
  missing: "border-amber-500/50 text-amber-300",
};
const CI_TEXT: Record<string, string> = { failure: STATE_COLOR.blocked.text, success: STATE_COLOR.done.text, pending: STATE_COLOR.ci.text };

export function CIView({ project, selected, onSelect }: { project: ProjectTasks; selected: string; onSelect: (id: string) => void }) {
  const t = useT();
  // The merge queue moves during a run.
  const { data, error } = useProjectJSON<CiResponse>(project, "ci", 15_000);
  if (!data) return <Status loading="ci.loading" error={error} failed="ci.failed" />;
  const ci: CiResponse = { ...data, workflows: data.workflows ?? [], warnings: data.warnings ?? [] };
  const { active, finished } = prTasks(project.tasks);
  const queue = ci.merge_queue;
  const title = new Map(project.tasks.map((x) => [x.id, x.title]));

  return (
    <div className="h-full space-y-6 overflow-y-auto p-5">
      {ci.warnings.length > 0 && (
        <section aria-label={t("ci.warnings")} className="rounded-lg border border-amber-500/40 bg-amber-500/10 px-3 py-2 text-xs text-amber-200">
          <h3 className="mb-1 flex items-center gap-1.5 font-medium">
            <AlertTriangle className="size-3.5 shrink-0" /> {t("ci.warnings")}
          </h3>
          <ul className="list-disc space-y-0.5 pl-5">
            {ci.warnings.map((w) => (
              <li key={w}>{w}</li>
            ))}
          </ul>
        </section>
      )}

      <section>
        <h3 className={h3}>{t("ci.pipeline")}</h3>
        <ol className="flex items-stretch gap-1 overflow-x-auto">
          {pipelineStages(ci).map((s, i) => (
            <li key={s.key} className="flex min-w-44 flex-1 items-stretch gap-1">
              {i > 0 && <ChevronRight className="size-4 shrink-0 self-center text-muted-fg/70" aria-hidden />}
              <div className={`flex-1 rounded-lg border bg-card p-3 ${s.state === "off" ? "border-line opacity-70" : s.state === "missing" ? "border-amber-500/40" : "border-line-strong"}`}>
                <div className="mb-1.5 flex items-center gap-2">
                  <span className="text-[13px] font-semibold">{s.title}</span>
                  <span className={`ml-auto rounded border px-1 text-3xs ${STATE[s.state]}`}>{t(`ci.state.${s.state}`)}</span>
                </div>
                <p className="text-2xs leading-relaxed text-muted-fg">{s.detail}</p>
              </div>
            </li>
          ))}
        </ol>
      </section>

      <section>
        <h3 className={h3}>{t("ci.prs")}</h3>
        {active.length === 0 ? (
          <p className={note}>{t("ci.prs.none")}</p>
        ) : (
          <ul className="divide-y divide-line rounded-lg border border-line">
            {active.map((x) => (
              <PrRow key={x.id} task={x} selected={selected === x.id} retries={maxRetries(ci.config)} onSelect={onSelect} />
            ))}
          </ul>
        )}
        {finished.length > 0 && <p className={`mt-1.5 ${note}`}>{t("ci.prs.finished", { count: finished.length })}</p>}
      </section>

      {queue?.enabled && (
        <section>
          <h3 className={h3}>{t("ci.queue")}</h3>
          {(queue.entries ?? []).length === 0 ? (
            <p className={note}>{t("ci.queue.empty")}</p>
          ) : (
            <ul className="divide-y divide-line rounded-lg border border-line">
              {queue.entries.map((e) => (
                <li key={`${e.task_id}:${e.enqueued_at}`} className="flex items-center gap-3 px-3 py-1.5 text-xs">
                  <span className="w-10 shrink-0 text-2xs tabular-nums text-muted-fg">{e.position === 1 ? t("ci.queue.next") : e.position ? `#${e.position}` : ""}</span>
                  <button type="button" onClick={() => onSelect(e.task_id)} className="w-20 shrink-0 truncate text-left font-mono text-2xs text-muted-fg hover:text-fg">
                    {e.task_id}
                  </button>
                  <span className="min-w-0 flex-1 truncate" title={e.reason}>
                    {title.get(e.task_id) ?? ""}
                    {e.reason && <span className="text-muted-fg"> · {e.reason}</span>}
                  </span>
                  {e.requeues > 0 && <span className="shrink-0 text-2xs text-amber-300">{t("ci.queue.requeues", { count: e.requeues })}</span>}
                  <span className={`shrink-0 text-2xs ${e.state === "merged" ? "text-emerald-400" : e.state === "ejected" ? "text-amber-300" : "text-sky-400"}`}>{t(`ci.queue.state.${e.state}`)}</span>
                </li>
              ))}
            </ul>
          )}
        </section>
      )}

      <section>
        <h3 className={h3}>{t("ci.workflows")}</h3>
        {ci.workflows.length === 0 ? (
          <p className={note}>{t("ci.workflows.none")}</p>
        ) : (
          <div className="space-y-4">
            {ci.workflows.map((w) => (
              <Workflow key={w.file} workflow={w} project={project} />
            ))}
          </div>
        )}
      </section>
    </div>
  );
}

function PrRow({ task, selected, retries, onSelect }: { task: Task; selected: boolean; retries: number; onSelect: (id: string) => void }) {
  const t = useT();
  const ci = task.ci_status ?? "pending";
  const known = ci === "success" || ci === "failure" || ci === "pending";
  return (
    <li className={`flex items-center gap-3 px-3 py-1.5 text-xs ${selected ? "bg-sidebar-accent" : ""}`}>
      <StatusDot status={task.status} />
      <button type="button" onClick={() => onSelect(task.id)} className="flex min-w-0 flex-1 items-center gap-3 text-left hover:text-fg">
        <span className="w-20 shrink-0 truncate font-mono text-2xs text-muted-fg">{task.id}</span>
        <span className="truncate text-[13px]">{task.title}</span>
      </button>
      {!!task.ci_attempts && <span className="shrink-0 text-2xs tabular-nums text-muted-fg">{t("ci.prs.attempt", { n: task.ci_attempts, max: retries })}</span>}
      <span className={`shrink-0 text-2xs ${CI_TEXT[ci] ?? "text-muted-fg"}`}>{t("tasks.props.ci", { status: known ? t(`tasks.props.ci.${ci}`) : ci })}</span>
      <a
        href={task.pr_url}
        onClick={(e) => (e.preventDefault(), void Browser.OpenURL(task.pr_url!))}
        className="flex shrink-0 items-center gap-1 font-mono text-2xs text-muted-fg hover:text-fg"
      >
        <GitPullRequest className="size-3.5" /> {prLabel(task.pr_url!)}
      </a>
    </li>
  );
}

// One workflow file: what triggers it, and its jobs as a graph, each job one
// column after the jobs it needs.
function Workflow({ workflow: w, project }: { workflow: CiWorkflow; project: ProjectRef }) {
  const t = useT();
  const { jobs, drawing: d } = jobGraph(w);
  const nodes = useMemo<CanvasNode[]>(
    () =>
      jobs.flatMap((j) => {
        const p = d.pos.get(j.id);
        return p ? [{ id: j.id, rect: { x: p.x, y: p.y, w: CARD_W, h: CARD_H }, tone: "#71717a" }] : [];
      }),
    [jobs, d],
  );
  return (
    <section className="rounded-lg border border-line">
      <header className="flex flex-wrap items-center gap-x-3 gap-y-1 border-b border-line px-3 py-2">
        <span className="text-[13px] font-semibold">{w.name || w.file}</span>
        <span className="font-mono text-2xs text-muted-fg">{w.file}</span>
        {(w.triggers ?? []).length > 0 && <span className="font-mono text-3xs text-muted-fg/80">{fmt.list(w.triggers!)}</span>}
        <span className={`ml-auto rounded border px-1 text-3xs ${w.runs_on_pull_requests ? STATE.on : STATE.off}`}>{t(w.runs_on_pull_requests ? "ci.workflow.on_prs" : "ci.workflow.not_on_prs")}</span>
      </header>
      {w.parse_error ? (
        <p className="px-3 py-2 text-xs text-amber-300">{t("ci.workflow.unreadable", { error: w.parse_error })}</p>
      ) : jobs.length === 0 ? (
        <p className={`px-3 py-2 ${note}`}>{t("ci.workflow.no_jobs")}</p>
      ) : (
        <GraphCanvas
          drawing={d}
          nodes={nodes}
          viewKey={ciGraphKey(projectBase(project), w.file)}
          label={t("canvas.label.ci", { workflow: w.name || w.file })}
          wheel="after-activate"
          height={360}
        >
          <svg width={d.width} height={d.height} className="absolute inset-0 overflow-visible" aria-hidden>
            {d.edges.map((e) => (
              <path key={`${e.source}>${e.target}`} d={e.d} fill="none" strokeWidth={1.5} className="stroke-white/20" />
            ))}
          </svg>
          {jobs.map((j) => {
            const p = d.pos.get(j.id);
            if (!p) return null;
            const steps = j.steps ?? [];
            return (
              <div
                key={j.id}
                data-canvas-node={j.id}
                title={j.parse_error || steps.join("\n")}
                className={`absolute flex flex-col justify-center gap-0.5 overflow-hidden rounded-md border bg-card px-2.5 py-1.5 ${j.parse_error ? "border-amber-500/50" : "border-line-strong"}`}
                style={{ left: p.x, top: p.y, width: CARD_W, height: CARD_H }}
              >
                <span className="truncate text-xs">{j.name || j.id}</span>
                <span className="truncate font-mono text-3xs text-muted-fg">
                  {j.id} · {t("ci.job.steps", { count: steps.length })}
                </span>
              </div>
            );
          })}
        </GraphCanvas>
      )}
    </section>
  );
}

// ---- Review ----

const rate = (n: number, of: number) => (of > 0 ? fmt.percent(n / of) : "–");

export function ReviewView({ project }: { project: ProjectTasks }) {
  const t = useT();
  const { data, error } = useProjectJSON<Metrics>(project, "agent-metrics", 30_000);
  if (!data) return <Status loading="review.loading" error={error} failed="review.failed" />;
  const m = data.total;
  if (!m.attempts) return <p className="p-6 text-center text-sm text-muted-fg">{t("review.empty")}</p>;
  const fixed = fixedRate(m);
  const kpis: { label: string; value: string; hint: string; bad?: boolean }[] = [
    { label: t("review.kpi.first_try"), value: rate(m.first_attempt, m.done_tasks), hint: t("review.kpi.first_try.hint", { n: m.first_attempt, total: m.done_tasks }) },
    { label: t("review.kpi.sent_back"), value: rate(m.sent_back, m.verified), hint: t("review.kpi.sent_back.hint", { n: m.sent_back, total: m.verified }) },
    { label: t("review.kpi.fixed"), value: fixed === undefined ? "–" : fmt.percent(fixed), hint: t("review.kpi.fixed.hint", { n: m.findings_fixed, ignored: m.findings_ignored }) },
    {
      label: t("review.kpi.ci_fail"),
      value: rate(m.ci_failed_after_verify, m.ci_after_verify),
      hint: t("review.kpi.ci_fail.hint", { n: m.ci_failed_after_verify, total: m.ci_after_verify }),
      bad: m.ci_failed_after_verify > 0,
    },
  ];
  return (
    <div className="h-full space-y-6 overflow-y-auto p-5">
      <p className={note}>{t("review.summary", { count: m.attempts, tasks: m.tasks })}</p>
      <div className="grid grid-cols-2 gap-3 xl:grid-cols-4">
        {kpis.map((k) => (
          <div key={k.label} className="rounded-lg border border-line bg-card p-3">
            <p className="text-2xs text-muted-fg">{k.label}</p>
            <p className={`mt-1 text-2xl font-semibold tabular-nums ${k.bad ? "text-amber-300" : ""}`}>{k.value}</p>
            <p className="mt-0.5 text-2xs text-muted-fg tabular-nums">{k.hint}</p>
          </div>
        ))}
      </div>
      {m.model_mismatches > 0 && (
        <p className="flex items-center gap-1.5 text-xs text-amber-300">
          <AlertTriangle className="size-3.5 shrink-0" /> {t("review.mismatches", { count: m.model_mismatches })}
        </p>
      )}
      <Rows title={t("review.by_route")} rows={data.by_route ?? []} />
      <Rows title={t("review.by_tier")} rows={data.by_tier ?? []} />
      <Rows title={t("review.by_reviewer")} rows={data.by_reviewer ?? []} reviewer />
    </div>
  );
}

const COLS: MessageKey[] = ["review.col.attempts", "review.col.first_try", "review.col.sent_back", "review.col.fixed", "review.col.ci_fail", "review.col.retries", "review.col.cost"];

// A reviewer's row has no task figures (first attempt, retries, cost): those
// are the writing agent's.
const REVIEWER_COLS: MessageKey[] = ["review.col.reviewed", "review.col.sent_back", "review.col.fixed", "review.col.ci_fail"];

function Rows({ title, rows, reviewer }: { title: string; rows: MetricsRow[]; reviewer?: boolean }) {
  const t = useT();
  if (rows.length === 0) return null;
  const td = "border-b border-line px-2 py-1.5 text-right tabular-nums";
  return (
    <section>
      <h3 className={h3}>{title}</h3>
      <div className="overflow-x-auto">
        <table className="w-full border-separate border-spacing-0 text-xs">
          <thead className="text-2xs text-muted-fg">
            <tr>
              <th className="border-b border-line px-2 py-1.5 text-left font-medium">{title}</th>
              {(reviewer ? REVIEWER_COLS : COLS).map((c) => (
                <th key={c} className="border-b border-line px-2 py-1.5 text-right font-medium">
                  {t(c)}
                </th>
              ))}
            </tr>
          </thead>
          <tbody>
            {rows.map((r) => {
              const fixed = fixedRate(r);
              return (
                <tr key={r.key}>
                  <td className="border-b border-line px-2 py-1.5 font-mono text-2xs">{r.key}</td>
                  <td className={td}>{fmt.number(r.attempts)}</td>
                  {!reviewer && <td className={td}>{rate(r.first_attempt, r.done_tasks)}</td>}
                  <td className={td}>{rate(r.sent_back, r.verified)}</td>
                  <td className={td}>{fixed === undefined ? "–" : fmt.percent(fixed)}</td>
                  <td className={`${td} ${r.ci_failed_after_verify > 0 ? "text-amber-300" : ""}`}>{rate(r.ci_failed_after_verify, r.ci_after_verify)}</td>
                  {!reviewer && <td className={td}>{r.done_tasks ? fmt.number(r.retries_per_done) : "–"}</td>}
                  {!reviewer && <td className={td}>{r.done_tasks ? fmt.usd(r.cost_per_done_usd) : "–"}</td>}
                </tr>
              );
            })}
          </tbody>
        </table>
      </div>
    </section>
  );
}
