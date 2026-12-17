import { useEffect, useState } from "react";
import { AlertTriangle, FlaskConical, Play, ShieldCheck } from "lucide-react";
import { projectBase, type ProjectRef, type ProjectTasks } from "../api";
import { fmt, useT, type MessageKey } from "../i18n";
import { errorText } from "../taskApi";
import {
  artifacts,
  byAttention,
  fileURL,
  findingCounts,
  kindOf,
  readEvidence,
  reportPath,
  runKey,
  traceCommand,
  type Artifact,
  type E2EReport,
  type E2ERun,
  type E2EStatus,
  type E2ETest,
  type Evidence,
  type TestsResponse,
} from "../testRuns";

// The Tasks tab's Tests view (web/src/pages/TestsPage.tsx: every E2E run the
// local verify made on a task attempt, and what each test left behind) and a
// task's evidence block (web/src/components/TaskEvidence.tsx). Same endpoints,
// served in-process under /p/<project>/api/tests.
//
// Artifacts stay inside the window: nothing outside it can reach these URLs
// (the app has no listener), so there is no browser to hand a link to, and the
// webview does not download. An image is a thumbnail that opens larger, a
// video a link that plays it in the same viewer, and a trace the command that
// opens it, to copy.

// One of the project's dashboard reads, re-read every `every` ms (0: read
// once); a failed read keeps what the view had and says why. As Delivery.tsx's.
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
    const timer = every > 0 ? window.setInterval(read, every) : 0;
    return () => {
      live = false;
      window.clearInterval(timer);
    };
  }, [base, path, every]);
  return state;
}

const ENABLE_SNIPPET = `verify:
  enabled: true
  e2e: [pnpm exec playwright test]
  e2e_report: e2e-report.json`;

const note = "text-xs text-muted-fg";

function Status({ loading, error, failed }: { loading: MessageKey; error: string; failed: MessageKey }) {
  const t = useT();
  return <p className={`p-6 text-center text-sm ${error ? "text-red-300" : "text-muted-fg"}`}>{error ? t(failed, { error }) : t(loading)}</p>;
}

export function TestsView({ project, onSelect }: { project: ProjectTasks; onSelect: (id: string) => void }) {
  const t = useT();
  // A new run arrives while the project runs.
  const { data, error } = useProjectJSON<TestsResponse>(project, "tests", 15_000);
  const [picked, setPicked] = useState("");
  if (!data) return <Status loading="tests.loading" error={error} failed="tests.failed" />;
  const runs = data.runs ?? [];
  if (runs.length === 0) {
    return (
      <div className="h-full overflow-y-auto p-5 select-text">
        <section className="mx-auto max-w-xl space-y-3 rounded-lg border border-line bg-card p-4 text-[13px]">
          <h3 className="flex items-center gap-2 font-medium">
            <FlaskConical className="size-4" strokeWidth={1.75} aria-hidden /> {t("tests.empty_title")}
          </h3>
          <p className="text-muted-fg">{t("tests.empty_body")}</p>
          <pre className="overflow-x-auto rounded-md border border-line bg-bg p-3 font-mono text-xs">{ENABLE_SNIPPET}</pre>
        </section>
      </div>
    );
  }
  const run = runs.find((r) => runKey(r) === picked) ?? runs[0];
  const title = new Map(project.tasks.map((x) => [x.id, x.title]));

  return (
    <div className="flex h-full">
      <nav aria-label={t("tests.runs")} className="flex w-72 shrink-0 flex-col overflow-y-auto border-r border-line">
        <span className="px-4 pt-3 pb-2 text-xs font-medium text-muted-fg">{t("tests.runs")}</span>
        {runs.map((r) => {
          const key = runKey(r);
          return (
            <button
              key={key}
              type="button"
              aria-current={key === runKey(run) ? "true" : undefined}
              onClick={() => setPicked(key)}
              className={`flex w-full flex-col gap-1 border-b border-line px-4 py-2 text-left ${key === runKey(run) ? "bg-sidebar-accent" : "hover:bg-white/5"}`}
            >
              <span className="flex items-center gap-2">
                <span className={`size-2 shrink-0 rounded-full ${r.failed > 0 ? "bg-red-500" : "bg-emerald-500"}`} aria-hidden />
                <span className="truncate font-mono text-2xs">{r.task_id}</span>
                <span className="shrink-0 text-2xs text-muted-fg">{t("tests.attempt", { n: r.attempt })}</span>
                <span className="ml-auto shrink-0 text-2xs text-muted-fg/70 tabular-nums">{fmt.relative(r.at)}</span>
              </span>
              <span className="truncate text-xs">{title.get(r.task_id) ?? ""}</span>
              <span className="text-2xs text-muted-fg">
                {t("tests.passed_count", { count: r.passed })} · {t("tests.failed_count", { count: r.failed })}
                {r.flaky > 0 && ` · ${t("tests.flaky_count", { count: r.flaky })}`}
              </span>
            </button>
          );
        })}
      </nav>
      <RunReport key={runKey(run)} project={project} run={run} title={title.get(run.task_id) ?? ""} onSelect={onSelect} />
    </div>
  );
}

const TONE: Record<E2EStatus, { text: string; dot: string }> = {
  passed: { text: "text-emerald-400", dot: "bg-emerald-500" },
  failed: { text: "text-red-400", dot: "bg-red-500" },
  flaky: { text: "text-amber-300", dot: "bg-amber-400" },
  skipped: { text: "text-muted-fg", dot: "bg-muted-fg" },
};

// One run: its counts, what broke the run itself, and each test, the ones that
// need attention first. A report never changes once written: read once.
function RunReport({ project, run, title, onSelect }: { project: ProjectRef; run: E2ERun; title: string; onSelect: (id: string) => void }) {
  const t = useT();
  const { data, error } = useProjectJSON<E2EReport>(project, reportPath(run), 0);
  if (!data) {
    return (
      <div className="min-w-0 flex-1">
        <Status loading="tests.report_loading" error={error} failed="tests.report_failed" />
      </div>
    );
  }
  const tests = data.tests ?? [];
  const errors = data.errors ?? [];
  const stats = data.stats ?? run;
  return (
    <section aria-label={`${run.task_id} — ${t("tests.attempt", { n: run.attempt })}`} className="min-w-0 flex-1 space-y-4 overflow-y-auto p-5 text-[13px] select-text">
      <div className="flex flex-wrap items-center gap-x-4 gap-y-1.5">
        <button type="button" title={t("tests.open_task")} onClick={() => onSelect(run.task_id)} className="flex min-w-0 items-baseline gap-2 text-left hover:text-accent-soft">
          <span className="shrink-0 font-mono text-xs text-muted-fg">{run.task_id}</span>
          <span className="truncate text-[15px] font-semibold">{title || t("tests.open_task")}</span>
        </button>
        <span className={note}>{t("tests.attempt", { n: run.attempt })}</span>
        <span className="text-xs text-emerald-400">{t("tests.passed_count", { count: stats.passed })}</span>
        <span className={`text-xs ${stats.failed > 0 ? "text-red-400" : "text-muted-fg"}`}>{t("tests.failed_count", { count: stats.failed })}</span>
        {stats.flaky > 0 && <span className="text-xs text-amber-300">{t("tests.flaky_count", { count: stats.flaky })}</span>}
        {stats.skipped > 0 && <span className={note}>{t("tests.skipped_count", { count: stats.skipped })}</span>}
        {data.app_url && <span className={`ml-auto ${note}`}>{t("tests.app_at", { url: data.app_url })}</span>}
      </div>

      {errors.length > 0 && (
        <div className="rounded-lg border border-red-500/40 bg-red-500/10 px-3 py-2 text-xs text-red-200">
          <h3 className="mb-1 flex items-center gap-1.5 font-medium">
            <AlertTriangle className="size-3.5 shrink-0" /> {t("tests.run_errors")}
          </h3>
          {errors.map((e, i) => (
            <pre key={i} className="font-mono whitespace-pre-wrap">{e}</pre>
          ))}
        </div>
      )}

      {tests.length === 0 ? (
        <p className={note}>{t("tests.no_tests")}</p>
      ) : (
        <ul className="divide-y divide-line rounded-lg border border-line">
          {byAttention(tests).map((x, i) => (
            <TestRow key={`${x.file}:${x.line}:${x.project ?? ""}:${i}`} project={project} run={run} test={x} />
          ))}
        </ul>
      )}
    </section>
  );
}

// A test is a row (status, name, retries or time). A failing or flaky one
// opens on what it left behind: the error, its steps and its artifacts.
function TestRow({ project, run, test }: { project: ProjectRef; run: E2ERun; test: E2ETest }) {
  const t = useT();
  const tone = TONE[test.status] ?? TONE.skipped;
  const open = test.status === "failed" || test.status === "flaky";
  const steps = test.steps ?? [];
  const left = artifacts(test);
  return (
    <li>
      <details open={open}>
        <summary className="grid cursor-pointer list-none grid-cols-[84px_minmax(0,1fr)_auto] items-center gap-x-3 px-3 py-2">
          <span className={`flex items-center gap-1.5 text-xs ${tone.text}`}>
            <span className={`size-1.5 shrink-0 rounded-full ${tone.dot}`} aria-hidden />
            {TONE[test.status] ? t(`tests.status.${test.status}`) : test.status}
          </span>
          <span className="truncate">{test.title}</span>
          <span className="text-right text-2xs text-muted-fg tabular-nums">
            {test.retries > 0 ? t("tests.retries", { count: test.retries }) : fmt.unit(Math.round(test.duration_ms / 100) / 10, "second")}
          </span>
        </summary>
        <div className={`mx-3 mb-3 flex flex-col gap-3 rounded-lg border bg-card p-3 ${open ? "border-red-500/30" : "border-line"}`}>
          <p className="font-mono text-2xs text-muted-fg">{test.location ?? `${test.file}:${test.line}`}</p>
          {test.error && (
            <div className="space-y-1">
              <p className={note}>{t("tests.error_context")}</p>
              <pre className="max-h-72 overflow-auto rounded-md border border-line bg-bg p-2.5 font-mono text-xs whitespace-pre-wrap text-red-300">{test.error}</pre>
            </div>
          )}
          {steps.length > 0 && (
            <div className="space-y-1">
              <p className={note}>{open ? t("tests.last_step") : t("tests.steps")}</p>
              <p>{steps[steps.length - 1]}</p>
              {steps.length > 1 && (
                <details>
                  <summary className={`cursor-pointer ${note}`}>
                    {t("tests.steps")} ({steps.length})
                  </summary>
                  <ol className="mt-1 list-decimal space-y-0.5 pl-5 text-xs">
                    {steps.map((s, i) => (
                      <li key={i}>{s}</li>
                    ))}
                  </ol>
                </details>
              )}
            </div>
          )}
          <Artifacts project={project} run={run} items={left} title={test.title} />
        </div>
      </details>
    </li>
  );
}

// What a test left: each image a thumbnail and each video a link, both opening
// in the viewer; each trace the command that opens it.
function Artifacts({ project, run, items, title }: { project: ProjectRef; run: Pick<E2ERun, "run_id" | "task_id" | "attempt">; items: Artifact[]; title: string }) {
  const t = useT();
  const [viewing, setViewing] = useState<Artifact | null>(null);
  const [copied, setCopied] = useState("");
  if (items.length === 0) return null;
  const url = (a: Artifact) => fileURL(project, run, a.path);
  const images = items.filter((a) => a.kind === "image");
  const copy = async (a: Artifact) => {
    try {
      await navigator.clipboard.writeText(traceCommand(a.source));
      setCopied(a.path);
      window.setTimeout(() => setCopied(""), 1500);
    } catch {
      // the command is on screen to copy by hand
    }
  };
  return (
    <div className="space-y-2">
      {images.length > 0 && (
        <div className="flex flex-wrap gap-2">
          {images.map((a) => (
            <button key={a.path} type="button" title={t("tests.screenshot")} onClick={() => setViewing(a)} className="cursor-zoom-in overflow-hidden rounded-md border border-line-strong hover:border-accent/60">
              <img src={url(a)} alt={`${t("tests.screenshot")}: ${title}`} loading="lazy" className="h-24 w-40 object-cover object-top" />
            </button>
          ))}
        </div>
      )}
      {items.map((a) =>
        a.kind === "video" ? (
          <button key={a.path} type="button" onClick={() => setViewing(a)} className="flex items-center gap-1.5 text-xs text-accent-soft hover:underline">
            <Play className="size-3.5" /> {t("tests.video")}
          </button>
        ) : a.kind === "trace" ? (
          <p key={a.path} className="flex flex-wrap items-center gap-x-2 gap-y-1 text-xs text-muted-fg">
            <span className="text-fg">{t("tests.trace")}</span>
            {a.source && (
              <>
                {t("tests.trace_hint")} <code className="font-mono break-all text-fg">{traceCommand(a.source)}</code>
                <button type="button" onClick={() => void copy(a)} className="rounded border border-line-strong px-1.5 py-0.5 text-2xs hover:bg-white/10 hover:text-fg">
                  {copied === a.path ? t("common.copied") : t("tests.copy_command")}
                </button>
              </>
            )}
          </p>
        ) : null,
      )}
      {viewing && <Viewer src={url(viewing)} kind={viewing.kind} label={`${t(viewing.kind === "video" ? "tests.video" : "tests.screenshot")}: ${title}`} onClose={() => setViewing(null)} />}
    </div>
  );
}

// An image or a video over the window, as large as it fits; a click outside
// it, or Escape, closes it.
function Viewer({ src, kind, label, onClose }: { src: string; kind: Artifact["kind"]; label: string; onClose: () => void }) {
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => e.key === "Escape" && onClose();
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [onClose]);
  const fit = "max-h-full max-w-full rounded-md border border-line-strong shadow-2xl shadow-black/60";
  return (
    <div role="dialog" aria-modal="true" aria-label={label} className="fixed inset-0 z-50 flex cursor-zoom-out items-center justify-center bg-black/80 p-8" onMouseDown={(e) => e.target === e.currentTarget && onClose()}>
      {kind === "video" ? <video src={src} controls autoPlay className={`${fit} cursor-auto`} /> : <img src={src} alt={label} onClick={onClose} className={`${fit} object-contain`} />}
    </div>
  );
}

// ---- A task's evidence ----

const VERDICT: Record<Evidence["verdict"], MessageKey> = {
  passed: "evidence.verdict.passed",
  failed: "evidence.verdict.failed",
  review_unavailable: "evidence.verdict.review_unavailable",
};

// What orch's local verify proved about the task's pushed attempt (#520): the
// checks it ran, what the app served, the review, the change in numbers and the
// E2E run with the walk-throughs of the tests tagged @evidence. Nothing when
// the task has no evidence (a 404), or while it cannot be read.
export function TaskEvidence({ project, taskId }: { project: ProjectRef; taskId: string }) {
  const t = useT();
  // A new attempt's verify rewrites it.
  const read = useProjectJSON<unknown>(project, `tests/evidence/${encodeURIComponent(taskId)}`, 30_000);
  const data = readEvidence(read.data);
  if (!data) return null;
  const probes = data.probes ?? [];
  const review = data.review;
  const counts = review ? findingCounts(review) : undefined;
  const e2e = data.e2e;
  return (
    <section aria-labelledby="task-evidence" className="space-y-3 rounded-[10px] border border-line-strong px-4 py-3">
      <h2 id="task-evidence" className="flex items-center gap-1.5 text-xs font-medium text-muted-fg">
        <ShieldCheck className="size-3.5" aria-hidden /> {t("evidence.title")}
      </h2>
      <p className="text-sm font-medium">
        <span className={data.verdict === "failed" ? "text-red-400" : data.verdict === "passed" ? "text-emerald-400" : "text-amber-300"}>{t(VERDICT[data.verdict] ?? "evidence.verdict.failed")}</span>
        {" · "}
        {t("tests.attempt", { n: data.attempt })}
        {data.head_sha && <span className="font-mono"> · {data.head_sha.slice(0, 7)}</span>}
      </p>
      {data.checks.length > 0 && (
        <ul className="space-y-1 text-xs">
          {data.checks.map((c, i) => (
            <li key={i} className="flex gap-2">
              <span className="w-16 shrink-0 text-muted-fg">{c.kind ?? ""}</span>
              <code className="min-w-0 flex-1 truncate font-mono" title={c.command}>{c.command}</code>
              <span className="shrink-0 text-muted-fg tabular-nums">{fmt.unit(Math.round(c.duration_s * 10) / 10, "second")}</span>
            </li>
          ))}
        </ul>
      )}
      {probes.length > 0 && (
        <ul className="space-y-0.5 text-xs">
          {probes.map((p, i) => (
            <li key={i} className={p.ok ? "" : "text-red-400"}>
              <code className="font-mono">
                GET {p.path} → {p.status || "—"}
              </code>
              {p.detail ? ` · ${p.detail}` : ""}
            </li>
          ))}
        </ul>
      )}
      {review && counts && (
        <p className="text-xs">
          {review.unavailable
            ? t("evidence.not_reviewed", { reason: review.unavailable })
            : `${t("evidence.reviewed_by", { reviewer: review.reviewer ?? "?" })}: ${counts.blocking > 0 ? t("evidence.blocking", { count: counts.blocking }) : t("evidence.no_blocking")}${
                counts.minor > 0 ? ` · ${t("evidence.minor", { count: counts.minor })}` : ""
              }`}
        </p>
      )}
      {data.diff && <p className={note}>{t("evidence.diff", { files: data.diff.files, insertions: data.diff.insertions, deletions: data.diff.deletions })}</p>}
      {e2e && (
        <div className="space-y-2">
          <p className="text-xs">
            E2E: {t("tests.passed_count", { count: e2e.passed })} · {t("tests.failed_count", { count: e2e.failed })}
          </p>
          {(e2e.walkthroughs ?? []).map((w, i) => {
            const steps = w.steps ?? [];
            const media: Artifact[] = [w.screenshot, w.video].flatMap((path) => {
              const kind = path ? kindOf(path) : undefined;
              return path && kind ? [{ kind, name: kind, path, source: "" }] : [];
            });
            return (
              <div key={i} className="space-y-1.5">
                <p className="text-xs font-medium">{w.title}</p>
                {steps.length > 0 && (
                  <ol className="list-decimal pl-5 text-xs text-fg/85">
                    {steps.map((s, j) => (
                      <li key={j}>{s}</li>
                    ))}
                  </ol>
                )}
                <Artifacts project={project} run={data} items={media} title={w.title} />
              </div>
            );
          })}
        </div>
      )}
    </section>
  );
}
