import { useEffect, useState } from "react";
import { projectBase, type ProjectRef } from "../api";
import type { RunEvent } from "../runFeed";
import type { RunEstimate, RunNow } from "../runSummary";

// What the run panel reads off the project's dashboard API, served
// in-process (/p/<id>, or /r/<sid>/p/<id> for a server's project): /api/now
// and the last 1000 events every `every` ms while the run goes (the panel's
// count of tasks in progress, or /api/now's run.status), once more when it
// stops; /api/estimate, heavier (it reads every spend row), only
// when the run or its count of done tasks changes. A failed read keeps what
// the panel had. No project (a test, a folder orch has not described yet):
// nothing is read, and the feed is the log's alone.

export type RunData = { now: RunNow | null; events: RunEvent[]; estimate: RunEstimate | null };

async function getJSON<T>(url: string): Promise<T | null> {
  try {
    const res = await fetch(url);
    return res.ok ? ((await res.json()) as T) : null;
  } catch {
    return null;
  }
}

export function useRunData(project: ProjectRef | undefined, running: boolean, every = 5_000): RunData {
  const base = project ? projectBase(project) : "";
  const [now, setNow] = useState<RunNow | null>(null);
  const [events, setEvents] = useState<RunEvent[]>([]);
  const [estimate, setEstimate] = useState<RunEstimate | null>(null);

  useEffect(() => {
    if (!base) return;
    let cancelled = false;
    let timer: number | undefined;
    // The last answer's: a run waiting on CI or a budget has no task in progress.
    let live = false;
    const read = async () => {
      const [n, e] = await Promise.all([getJSON<RunNow>(`${base}/api/now`), getJSON<{ events?: RunEvent[] }>(`${base}/api/events?limit=1000`)]);
      if (cancelled) return;
      if (n) {
        setNow(n);
        live = n.run?.status === "live";
      }
      if (e) setEvents(e.events ?? []);
      if (running || live) timer = window.setTimeout(read, every);
    };
    void read();
    return () => {
      cancelled = true;
      window.clearTimeout(timer);
    };
  }, [base, running, every]);

  const runId = now?.run?.run_id ?? "";
  const done = now?.summary?.done ?? -1;
  // While a `--small` run lives, what is left of it is the small tasks alone.
  const small = now?.run?.status === "live" && now.run.only_small === true;
  useEffect(() => {
    if (!base || !runId) return;
    let cancelled = false;
    void getJSON<RunEstimate>(`${base}/api/estimate${small ? "?only_small=true" : ""}`).then((e) => {
      if (!cancelled && e) setEstimate(e);
    });
    return () => {
      cancelled = true;
    };
  }, [base, runId, done, running, small]);

  return { now, events, estimate };
}
