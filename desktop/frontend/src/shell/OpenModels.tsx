import { useCallback, useEffect, useRef, useState } from "react";
import { AlertTriangle, RefreshCw } from "lucide-react";
import { projectBase, type ProjectTasks } from "../api";
import { fmt, useT } from "../i18n";
import "../i18n/openModels";
import { causeWords, hasSmallRoute, idleWarning, stateKey, type OpenModels as Models, type RouterRoutes } from "../openModels";
import { errorText } from "../taskApi";

// The open models of a project with a small route (F31): whether their servers
// answer, what waits on them and which tasks went to a stronger model. Server
// addresses and route keys are the project's words: plain text only.

export type Scheduler = { every: (ms: number, fn: () => void) => () => void };

const timers: Scheduler = {
  every: (ms, fn) => {
    const timer = window.setInterval(fn, ms);
    return () => window.clearInterval(timer);
  },
};

const REFRESH_MS = 30_000;
const note = "text-2xs text-muted-fg";

type Props = { project: ProjectTasks; onSelect: (taskId: string) => void; scheduler?: Scheduler };

export function OpenModels(props: Props) {
  // Another project starts from nothing.
  return <View key={projectBase(props.project)} {...props} />;
}

type Problem = { old: boolean; detail: string };
type Read = { router: RouterRoutes; models: Models };

class Refused extends Error {
  constructor(
    readonly status: number,
    detail: string,
  ) {
    super(detail);
  }
}

async function getJSON<T>(url: string): Promise<T> {
  const res = await fetch(url);
  const text = await res.text();
  if (res.ok) return JSON.parse(text) as T;
  let detail = text;
  try {
    detail = (JSON.parse(text) as { detail?: string }).detail || text;
  } catch {
    // not JSON: the text is the detail
  }
  throw new Refused(res.status, detail || String(res.status));
}

// Read when shown, then every 30 s while the window shows it. A later read that
// fails keeps what the panel had and says why. data is null for a project with
// no small route.
function useOpenModels(base: string, scheduler: Scheduler) {
  const [data, setData] = useState<Read | null>(null);
  const [problem, setProblem] = useState<Problem | null>(null);
  const seq = useRef(0);
  const read = useCallback(async () => {
    const n = ++seq.current;
    try {
      const router = await getJSON<RouterRoutes>(`${base}/api/router`);
      if (!hasSmallRoute(router)) {
        if (n === seq.current) setData(null);
        return;
      }
      const models = await getJSON<Models>(`${base}/api/open-models`);
      if (n !== seq.current) return;
      setData({ router, models });
      setProblem(null);
    } catch (err) {
      if (n === seq.current) setProblem({ old: err instanceof Refused && err.status === 404, detail: errorText(err) });
    }
  }, [base]);
  useEffect(() => {
    void read();
    return scheduler.every(REFRESH_MS, () => {
      if (document.visibilityState !== "hidden") void read();
    });
  }, [read, scheduler]);
  return { data, problem, refresh: () => void read() };
}

function View({ project, onSelect, scheduler = timers }: Props) {
  const t = useT();
  const { data, problem, refresh } = useOpenModels(projectBase(project), scheduler);
  // Nothing to say until a small route is known, or a read fails.
  if (!data && !problem) return null;
  return (
    <section aria-label={t("delivery.open.title")} className="space-y-3 rounded-lg border border-line p-3 text-xs">
      <header className="flex flex-wrap items-center justify-between gap-2">
        <h3 className="text-[13px] font-semibold">{t("delivery.open.title")}</h3>
        <button type="button" onClick={refresh} className="flex items-center gap-1 rounded-md border border-line-strong px-2 py-0.5 text-2xs text-muted-fg hover:bg-white/8 hover:text-fg">
          <RefreshCw className="size-3" /> {t("delivery.open.refresh")}
        </button>
      </header>
      {problem &&
        (problem.old ? (
          <p className={note}>{t("delivery.open.old")}</p>
        ) : (
          <p role="alert" className="break-words text-red-300">
            {t("delivery.open.error", { error: problem.detail })}
          </p>
        ))}
      {data && <Servers models={data.models} />}
      {data && <Handovers models={data.models} onSelect={onSelect} />}
    </section>
  );
}

function Servers({ models }: { models: Models }) {
  const t = useT();
  if (models.servers.length === 0) return <p className={note}>{t("delivery.open.no_server")}</p>;
  return (
    <ul className="space-y-2">
      {models.servers.map((s, i) => {
        const state = stateKey(s.state);
        const down = s.state === "down";
        const idle = idleWarning(s);
        return (
          <li key={i} className={`rounded-md border px-2.5 py-2 ${down ? "border-red-500/50 bg-red-500/10" : "border-line"}`}>
            <p className="flex flex-wrap items-center gap-x-3 gap-y-0.5">
              <span className={`flex items-center gap-1.5 font-medium ${down ? "text-red-300" : "text-emerald-400"}`}>
                {down && <AlertTriangle className="size-3.5 shrink-0" />}
                {state ? t(state) : s.state}
              </span>
              <span className="font-mono text-2xs break-all select-text">{s.server}</span>
              <span className={`${note} tabular-nums`}>{t("delivery.open.tasks", { running: s.running, pending: s.pending })}</span>
            </p>
            <p className={`mt-0.5 font-mono break-all ${note}`}>{fmt.list(s.routes)}</p>
            {down && (
              <p role="alert" className="mt-1 break-words text-red-300">
                {t("delivery.open.down_note")}
              </p>
            )}
            {idle && <p className="mt-1 break-words text-amber-300">{idle}</p>}
          </li>
        );
      })}
    </ul>
  );
}

function Handovers({ models, onSelect }: { models: Models; onSelect: (taskId: string) => void }) {
  const t = useT();
  return (
    <div>
      <h4 className={note}>{t("delivery.open.handed_title")}</h4>
      {models.handovers.length === 0 ? (
        <p className="mt-1">{t("delivery.open.empty")}</p>
      ) : (
        <ul className="mt-1 max-h-40 space-y-0.5 overflow-y-auto">
          {models.handovers.map((h, i) => (
            <li key={i} className="flex flex-wrap items-baseline gap-x-2">
              <button type="button" onClick={() => onSelect(h.task)} className="min-w-0 text-left break-words hover:underline">
                {t("delivery.open.handed", { task: h.task, from: h.from, to: h.to, cause: causeWords(h.cause) })}
              </button>
              <span className={note}>{fmt.relative(h.at)}</span>
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}
