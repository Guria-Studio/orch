import { useEffect, useSyncExternalStore, type ReactNode } from "react";
import type { Absence } from "../absence";
import { projectBase, type Task, type Workspace } from "../api";
import { away, EVENTS_LIMIT, type Away } from "../away";
import { useT, type MessageKey } from "../i18n";
import type { RunEvent } from "../runFeed";
import "../i18n/runfeed";
import { formatUSD } from "./usageSpend";

// Home's "While you were away" card. What each project says is read once per
// absence and kept here, so leaving Home and coming back reads nothing again.

const AT_A_TIME = 4; // projects
const SHOWN = 5; // tasks in a line
const TIMEOUT_MS = 30_000;
// A server still reconnecting after a sleep is asked again.
const RETRY_MS = [5_000, 15_000, 30_000];

type Entry = { since: number };
const asked = new WeakSet<Entry>();
const reports = new WeakMap<Entry, Away>();
const waiting: (() => Promise<void>)[] = [];
const listeners = new Set<() => void>();
let reading = 0;
let version = 0;

function pump() {
  while (reading < AT_A_TIME && waiting.length) {
    reading++;
    void waiting.shift()!().finally(() => {
      reading--;
      pump();
    });
  }
}

async function get<T>(url: string): Promise<T> {
  const res = await fetch(url, { signal: AbortSignal.timeout(TIMEOUT_MS) });
  if (!res.ok) throw new Error(url);
  return (await res.json()) as T;
}

function queue(base: string, entry: Entry, tries: number) {
  waiting.push(async () => {
    try {
      const [{ events }, { tasks }] = await Promise.all([
        get<{ events: RunEvent[] }>(`${base}/api/events?limit=${EVENTS_LIMIT}`),
        get<{ tasks: Task[] }>(`${base}/api/tasks`),
      ]);
      reports.set(entry, away(events, tasks, entry.since));
      version++;
      listeners.forEach((l) => l());
    } catch {
      // Said of no project: the card is news, and the folder's row says its own trouble.
      if (tries < RETRY_MS.length) setTimeout(() => queue(base, entry, tries + 1), RETRY_MS[tries]);
    }
  });
  pump();
}

export function readAway(absence: Absence) {
  for (const [base, entry] of absence) {
    if (asked.has(entry)) continue;
    asked.add(entry);
    queue(base, entry, 0);
  }
}

const subscribe = (l: () => void) => {
  listeners.add(l);
  return () => void listeners.delete(l);
};

const hasNews = (a: Away) => a.done.length + a.handed.length + a.blocked.length + a.servers.length > 0 || !!a.cost || !!a.unpriced || !!a.incomplete || a.capped || a.end !== null;

// The run panel's words for how a run ended (runfeed.end.*).
const ENDS = new Set(["finished", "stopped", "stuck", "failed", "died"]);

type Props = {
  absence: Absence;
  workspaces: Workspace[];
  onOpenTask: (project: string, task: string) => void; // project: its projectBase
  onDismiss: () => void;
};

export function AwayCard({ absence, workspaces, onOpenTask, onDismiss }: Props) {
  const t = useT();
  useSyncExternalStore(subscribe, () => version);
  useEffect(() => readAway(absence), [absence]);

  const news = workspaces.flatMap((w) => {
    if (!w.project) return [];
    const base = projectBase(w.project);
    const entry = absence.get(base);
    const said = entry && reports.get(entry);
    return said && hasNews(said) ? [{ base, name: w.name, tasks: w.project.tasks, said }] : [];
  });
  if (news.length === 0) return null;

  const endLine = ({ reason }: { reason: string }) =>
    ENDS.has(reason) ? t("home.away.run", { reason: t(`runfeed.end.${reason}` as MessageKey).toLowerCase() }) : t("runfeed.ev.run_ended.unknown");

  return (
    <section aria-label={t("home.away.title")} className="rounded-lg border border-line bg-card px-3 py-2">
      <div className="mb-1 flex items-center gap-2">
        <h2 className="text-xs font-medium text-muted-fg">{t("home.away.title")}</h2>
        <button type="button" onClick={onDismiss} className="ml-auto text-2xs text-muted-fg hover:text-fg">
          {t("home.away.dismiss")}
        </button>
      </div>
      <div className="flex max-h-72 flex-col gap-2 overflow-y-auto">
        {news.map(({ base, name, tasks, said }) => {
          const line = (words: string, ids: string[]) =>
            ids.length > 0 && (
              <Line>
                <span>{words}</span>
                {ids.slice(0, SHOWN).map((id) => (
                  <button key={id} type="button" title={tasks.find((x) => x.id === id)?.title} onClick={() => onOpenTask(base, id)} className="rounded px-1 font-mono text-2xs hover:bg-white/8">
                    {id}
                  </button>
                ))}
                {ids.length > SHOWN && <span className="text-muted-fg">+{ids.length - SHOWN}</span>}
              </Line>
            );
          return (
            <div key={base}>
              <h3 className="truncate font-medium" title={name}>{name}</h3>
              {line(t("home.away.done", { count: said.done.length }), said.done)}
              {line(t("home.away.handed"), said.handed)}
              {line(t("home.away.blocked"), said.blocked)}
              {said.servers.map((s) => (
                <Line key={s.server}>
                  <span className="break-all">{t(s.back ? "home.away.resumed" : "home.away.paused", { server: s.server })}</span>
                </Line>
              ))}
              {!!said.cost && (
                <Line>
                  <span>{t("home.away.cost", { cost: formatUSD(said.cost) })}</span>
                </Line>
              )}
              {!!said.unpriced && (
                <Line>
                  <span>{t("home.away.unpriced", { count: said.unpriced })}</span>
                </Line>
              )}
              {said.incomplete && (
                <Line>
                  <span className="text-muted-fg">{t("home.away.incomplete")}</span>
                </Line>
              )}
              {(said.capped || said.end) && (
                <Line>
                  <span>{said.capped ? t("home.away.capped") : endLine(said.end!)}</span>
                </Line>
              )}
              {said.partial && (
                <Line>
                  <span className="text-muted-fg">{t("home.away.partial")}</span>
                </Line>
              )}
            </div>
          );
        })}
      </div>
    </section>
  );
}

const Line = ({ children }: { children: ReactNode }) => <p className="flex flex-wrap items-center gap-1 text-xs">{children}</p>;
