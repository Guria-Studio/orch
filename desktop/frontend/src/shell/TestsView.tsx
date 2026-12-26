import { useState } from "react";
import { AlertTriangle, FlaskConical } from "lucide-react";
import { type ProjectRef, type ProjectTasks } from "../api";
import { fmt, useT, type MessageKey } from "../i18n";
import { artifacts, byAttention, reportPath, runKey, suiteKey, type E2EReport, type E2ERun, type E2EStatus, type E2ETest, type TestsResponse } from "../testRuns";
import { Artifacts, note, useProjectJSON } from "./TaskEvidence";

// The Quality page's Tests view (web/src/pages/TestsPage.tsx: every E2E run the
// local verify made on a task attempt, and what each test left behind). A
// task's evidence block, which shares its reads and artifacts, is in
// TaskEvidence.tsx. Served in-process under /p/<project>/api/tests.
//
// Artifacts stay inside the window: nothing outside it can reach these URLs
// (the app has no listener), so there is no browser to hand a link to, and the
// webview does not download. An image is a thumbnail that opens larger, a
// video a link that plays it in the same viewer, and a trace the command that
// opens it, to copy.

const ENABLE_SNIPPET = `verify:
  enabled: true
  e2e: [pnpm exec playwright test]
  e2e_report: e2e-report.json`;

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
          const suite = suiteKey(r.suite);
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
                {suite && `${t(suite)} · `}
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
  const suite = suiteKey(run.suite);
  return (
    <section aria-label={`${run.task_id} — ${t("tests.attempt", { n: run.attempt })}`} className="min-w-0 flex-1 space-y-4 overflow-y-auto p-5 text-[13px] select-text">
      <div className="flex flex-wrap items-center gap-x-4 gap-y-1.5">
        <button type="button" title={t("tests.open_task")} onClick={() => onSelect(run.task_id)} className="flex min-w-0 items-baseline gap-2 text-left hover:text-accent-soft">
          <span className="shrink-0 font-mono text-xs text-muted-fg">{run.task_id}</span>
          <span className="truncate text-[15px] font-semibold">{title || t("tests.open_task")}</span>
        </button>
        <span className={note}>{t("tests.attempt", { n: run.attempt })}</span>
        {suite && <span className={note}>{t(suite)}</span>}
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
