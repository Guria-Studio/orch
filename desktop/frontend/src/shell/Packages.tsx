import { lazy, Suspense, useCallback, useEffect, useRef, useState } from "react";
import { ChevronDown, ChevronRight } from "lucide-react";
import { projectBase, type ProjectTasks } from "../api";
import { statusLabel } from "../board";
import { fmt, t as translate, useT } from "../i18n";
import "../i18n/packages";
import { OPEN_LINES, packageCost, readInTurn, type Cost, type Package, type PackageTask } from "../packages";
import { errorText, taskBase } from "../taskApi";
import type { TaskDiff, TaskDiffFile } from "../taskDiff";
import { suiteKey } from "../testRuns";
import { StatusDot } from "./bits";
import { FileDiff } from "./TaskChanges";

// The Quality page's Delivery view: what each package delivered — its tasks,
// their review and E2E, their cost, the closing agent's verdict, and its diff
// task by task. A screen to read: Accept and Send back stay on each task.
// Titles, reasons and the verdict are agents' words: plain text only.

const IntegrationSection = lazy(() => import("./Integration").then((m) => ({ default: m.IntegrationSection })));

const note = "text-2xs text-muted-fg";
const button = "rounded-md border border-line-strong px-2 py-0.5 text-2xs text-muted-fg hover:bg-white/8 hover:text-fg aria-expanded:bg-white/8 aria-expanded:text-fg";

type Project = { project: ProjectTasks; onSelect: (taskId: string) => void };

// A chunk that does not load leaves the packages on screen.
const OpenModels = lazy(() =>
  import("./OpenModels").then(
    (m) => ({ default: m.OpenModels }),
    () => ({ default: () => <></> }),
  ),
);

export function Packages(props: Project) {
  // Another project starts from nothing.
  return <View key={projectBase(props.project)} {...props} />;
}

type Problem = { old: boolean; detail: string };

// The packages, read again when a task changes and every 15 s. A later read
// that fails keeps what the view had and says why.
function usePackages(project: ProjectTasks) {
  const base = projectBase(project);
  const stamp = project.tasks.map((x) => `${x.id} ${x.status} ${x.last_updated}`).join("\n");
  const [data, setData] = useState<Package[] | null>(null);
  const [problem, setProblem] = useState<Problem | null>(null);
  const [tries, setTries] = useState(0);
  const seq = useRef(0);
  const read = useCallback(async () => {
    const n = ++seq.current;
    try {
      const res = await fetch(`${base}/api/packages`);
      const text = await res.text();
      if (n !== seq.current) return;
      if (res.ok) {
        setData(JSON.parse(text) as Package[]);
        setProblem(null);
      } else setProblem({ old: res.status === 404, detail: detailOf(text, res.status) });
    } catch (err) {
      if (n === seq.current) setProblem({ old: false, detail: errorText(err) });
    }
  }, [base]);
  useEffect(() => void read(), [read, stamp, tries]);
  useEffect(() => {
    const timer = window.setInterval(() => void read(), 15_000);
    return () => window.clearInterval(timer);
  }, [read]);
  return { data, problem, retry: () => setTries((n) => n + 1) };
}

function detailOf(text: string, status: number): string {
  try {
    const body = JSON.parse(text) as { detail?: string };
    if (body.detail) return body.detail;
  } catch {
    // not JSON: the text is the detail
  }
  return text || String(status);
}

function View({ project, onSelect }: Project) {
  const t = useT();
  const { data, problem, retry } = usePackages(project);
  const failed = problem && (
    <div className="flex flex-wrap items-center justify-center gap-2 text-center text-xs">
      <p role="alert" className={`break-words ${problem.old ? "text-muted-fg" : "text-red-300"}`}>
        {problem.old ? t("packages.old_server") : t("packages.error", { error: problem.detail })}
      </p>
      {!problem.old && (
        <button type="button" onClick={retry} className={button}>
          {t("packages.retry")}
        </button>
      )}
    </div>
  );
  if (!data) return <div className="p-6">{failed || <p className="text-center text-sm text-muted-fg">{t("packages.loading")}</p>}</div>;
  const costs = data.some((p) => p.tasks.some((x) => x.cost_usd !== undefined || x.cost_partial));
  return (
    <div className="h-full space-y-4 overflow-y-auto p-5">
      <Suspense fallback={null}>
        <IntegrationSection project={project} stamp={project.tasks.map((x) => `${x.id} ${x.status}`).join()} />
      </Suspense>
      {failed}
      <Suspense fallback={null}>
        <OpenModels project={project} onSelect={onSelect} />
      </Suspense>
      {costs && <p className={note}>{t("packages.cost_note")}</p>}
      {data.length === 0 ? (
        <p className="p-6 text-center text-sm text-muted-fg">{t("packages.empty")}</p>
      ) : (
        data.map((p) => <PackageCard key={p.id} pkg={p} project={project} onSelect={onSelect} />)
      )}
    </div>
  );
}

function costLine(cost: Cost | PackageTask, key: "packages.cost" | "packages.cost_total"): string {
  if (cost.cost_usd === undefined) return cost.cost_partial ? translate(key, { cost: translate("packages.cost_unknown") }) : "";
  const words = [fmt.usd(cost.cost_usd), cost.cost_estimated ? translate("usage.spend.tag_estimated") : "", cost.cost_partial ? translate("usage.spend.tag_partial") : ""];
  return translate(key, { cost: words.filter(Boolean).join(" · ") });
}

function e2eLine(e2e: PackageTask["e2e"]): string {
  if (!e2e) return "";
  const suite = suiteKey(e2e.suite);
  const c = e2e.counts;
  return [
    e2e.result ? translate(`packages.e2e_${e2e.result}`) : "E2E",
    suite ? translate(suite) : "",
    c ? translate("tests.passed_count", { count: c.passed }) : "",
    c ? translate("tests.failed_count", { count: c.failed }) : "",
    c?.flaky ? translate("tests.flaky_count", { count: c.flaky }) : "",
  ]
    .filter(Boolean)
    .join(" · ");
}

function PackageCard({ pkg, project, onSelect }: Project & { pkg: Package }) {
  const t = useT();
  const [full, setFull] = useState(false);
  const [open, setOpen] = useState<ReadonlySet<string>>(new Set());
  const diffs = useDiffs(project, pkg.tasks.map((x) => x.id).filter((id) => full || open.has(id)));
  const toggle = (id: string) => {
    const next = new Set(open);
    if (!next.delete(id)) next.add(id);
    setOpen(next);
  };
  const total = packageCost(pkg.tasks);
  return (
    <section aria-label={`${pkg.id} ${pkg.title}`.trim()} className="rounded-lg border border-line">
      <header className="flex flex-wrap items-center gap-x-3 gap-y-1 border-b border-line px-3 py-2">
        <h3 className="min-w-0 text-[13px] font-semibold break-words">{pkg.title ? `${pkg.id} · ${pkg.title}` : pkg.id}</h3>
        {total && <span className={`${note} tabular-nums`}>{costLine(total, "packages.cost_total")}</span>}
        <button type="button" aria-expanded={full} onClick={() => setFull(!full)} className={`ml-auto ${button}`}>
          {t("packages.full_diff")}
        </button>
      </header>
      <ul className="divide-y divide-line">
        {pkg.tasks.map((x) => (
          <li key={x.id} className="px-3 py-1.5 text-xs">
            <div className="flex items-center gap-2">
              <StatusDot status={x.status} />
              <button type="button" onClick={() => onSelect(x.id)} className="shrink-0 font-mono text-2xs text-muted-fg hover:text-fg">
                {x.id}
              </button>
              <span className="min-w-0 flex-1 truncate" title={x.title}>
                {x.title}
              </span>
              <span className="sr-only">{statusLabel(x.status)}</span>
              {!full && (
                <button type="button" aria-expanded={open.has(x.id)} aria-label={t("packages.task_diff", { task: x.id })} onClick={() => toggle(x.id)} className={button}>
                  {t("packages.diff")}
                </button>
              )}
            </div>
            <Facts task={x} />
            {!full && open.has(x.id) && <Diff id={x.id} diffs={diffs} />}
          </li>
        ))}
      </ul>
      <div className="border-t border-line px-3 py-2 text-xs">
        <h4 className={note}>{t("packages.verdict")}</h4>
        <p className={`break-words select-text ${pkg.verdict ? "" : "text-muted-fg"}`}>{pkg.verdict || t("packages.no_verdict")}</p>
      </div>
      {full && (
        <div className="space-y-3 border-t border-line px-3 py-2">
          {pkg.tasks.map((x) => (
            <div key={x.id}>
              <h4 className="text-xs font-medium break-words">{`${x.id} ${x.title}`.trim()}</h4>
              <Diff id={x.id} diffs={diffs} />
            </div>
          ))}
        </div>
      )}
    </section>
  );
}

function Facts({ task }: { task: PackageTask }) {
  const t = useT();
  const f = task.findings;
  const facts = [f ? t("packages.findings", { blocking: f.blocking, minor: f.minor }) : "", e2eLine(task.e2e), costLine(task, "packages.cost")].filter(Boolean);
  if (!facts.length && !task.review_unavailable && !task.review_fallback) return null;
  return (
    <div className={`mt-0.5 pl-4 break-words select-text ${note}`}>
      {facts.length > 0 && (
        <p className="flex flex-wrap gap-x-3 tabular-nums">
          {facts.map((fact) => (
            <span key={fact}>{fact}</span>
          ))}
        </p>
      )}
      {task.review_unavailable && <p className="text-amber-300">{t("packages.not_reviewed", { reason: task.review_unavailable })}</p>}
      {task.review_fallback && <p>{t("delivery.fallback", { reason: task.review_fallback })}</p>}
    </div>
  );
}

// ---- the diffs ----

type Entry = { stamp: string; diff?: TaskDiff; missing?: boolean; error?: string };
type Diffs = { entries: ReadonlyMap<string, Entry>; isOpen: (key: string) => boolean; toggle: (key: string) => void; retry: (id: string) => void };

const fileKey = (id: string, f: TaskDiffFile) => `${id}\n${f.path}`;

// The diffs of the tasks in ids, read in turn and shown as each comes; one is
// read again when its task changes, and shows the old one meanwhile. Leaving
// the view stops the reading.
function useDiffs(project: ProjectTasks, ids: string[]): Diffs {
  const [entries, setEntries] = useState<ReadonlyMap<string, Entry>>(new Map());
  const [opened, setOpened] = useState<ReadonlyMap<string, boolean>>(new Map());
  const [tries, setTries] = useState(0);
  const have = useRef(new Map<string, Entry>());
  const auto = useRef({ lines: 0, open: new Map<string, boolean>() });
  const stamps = new Map(project.tasks.map((x) => [x.id, x.last_updated]));
  const want = ids.map((id) => ({ id, stamp: stamps.get(id) ?? "" }));
  const base = projectBase(project);
  const wanted = JSON.stringify(want);
  useEffect(() => {
    const leave = new AbortController();
    const pending = (JSON.parse(wanted) as typeof want).filter((w) => have.current.get(w.id)?.stamp !== w.stamp);
    void readInTurn(pending, leave.signal, async ({ id, stamp }) => {
      const entry: Entry = { stamp };
      try {
        const res = await fetch(`${taskBase(project, id)}/diff`, { signal: leave.signal });
        const text = await res.text();
        if (res.ok) {
          const diff = JSON.parse(text) as TaskDiff;
          entry.diff = { ...diff, files: diff.files ?? [] };
          entry.missing = entry.diff.files.length === 0;
        } else if (res.status === 404) entry.missing = true;
        else entry.error = detailOf(text, res.status);
      } catch (err) {
        entry.error = errorText(err);
      }
      if (leave.signal.aborted) return;
      for (const f of entry.diff?.files ?? []) {
        const key = fileKey(id, f);
        if (auto.current.open.has(key)) continue;
        auto.current.lines += (f.patch ?? "").split("\n").length;
        auto.current.open.set(key, auto.current.lines <= OPEN_LINES);
      }
      have.current.set(id, entry);
      setEntries(new Map(have.current));
    });
    return () => leave.abort();
    // The base and the wanted tasks say all the reading needs of the project.
  }, [base, wanted, tries]);
  const isOpen = (key: string) => opened.get(key) ?? auto.current.open.get(key) ?? false;
  return {
    entries,
    isOpen,
    toggle: (key) => setOpened(new Map(opened).set(key, !isOpen(key))),
    retry: (id) => {
      have.current.delete(id);
      setEntries(new Map(have.current));
      setTries((n) => n + 1);
    },
  };
}

const NONE: never[] = [];

function Diff({ id, diffs }: { id: string; diffs: Diffs }) {
  const t = useT();
  const entry = diffs.entries.get(id);
  if (!entry) return <p className={`py-1 ${note}`}>{t("packages.diff_loading", { task: id })}</p>;
  if (entry.error !== undefined)
    return (
      <p className="flex flex-wrap items-center gap-2 py-1 text-2xs text-red-300">
        <span className="break-words">{t("shell.changes.failed", { error: entry.error })}</span>
        <button type="button" onClick={() => diffs.retry(id)} className={button}>
          {t("packages.retry")}
        </button>
      </p>
    );
  if (entry.missing || !entry.diff) return <p className={`py-1 ${note}`}>{t("packages.diff_missing", { task: id })}</p>;
  return (
    <ul className="flex flex-col py-1">
      {entry.diff.files.map((f) => {
        const key = fileKey(id, f);
        const open = diffs.isOpen(key);
        return (
          <li key={f.path} className="flex flex-col">
            <button type="button" aria-expanded={open} onClick={() => diffs.toggle(key)} className="flex h-6 min-w-0 items-center gap-1.5 rounded-md px-1 text-left text-xs hover:bg-white/5">
              {open ? <ChevronDown className="size-3 shrink-0 text-muted-fg" /> : <ChevronRight className="size-3 shrink-0 text-muted-fg" />}
              <span className="min-w-0 truncate" title={f.path}>
                {f.path}
              </span>
              <span className="ml-auto shrink-0 font-mono text-2xs tabular-nums">
                <span className="text-emerald-400">+{f.additions}</span> <span className="text-red-400">−{f.deletions}</span>
              </span>
            </button>
            {open && <FileDiff file={f} findings={NONE} />}
          </li>
        );
      })}
    </ul>
  );
}
