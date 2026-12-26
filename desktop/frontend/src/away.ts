import type { Task } from "./api";
import type { RunEvent } from "./runFeed";

// What happened in a project while the person was away: the rows of
// /api/events?limit=1000 after `since`, against the tasks of /api/tasks. Pure.

/** The limit to ask /api/events for, which is also the most it serves. */
export const EVENTS_LIMIT = 1000;

export type Away = {
  /** Task ids, each once per list, in the order of their first row. */
  done: string[];
  handed: string[];
  blocked: string[];
  /** Model servers paused or resumed; back is what its latest row says. */
  servers: { server: string; back: boolean }[];
  /** The run stopped at the hand-over cap. */
  capped: boolean;
  /** What the attempts that ended cost, in USD; absent when it is 0. */
  cost?: number;
  /** Attempts that ended with no price: not part of cost, and not free. */
  unpriced?: number;
  /** An attempt's row from an older version says no cost: cost falls short. */
  incomplete?: true;
  /** The latest run that ended; reason is run_ended's, "" when it names none. */
  end: { reason: string } | null;
  /** The rows were cut before reaching back to since. */
  partial: boolean;
};

const FINISHING = new Set(["success", "ci_success", "ci_no_checks", "pr_merged", "pr_auto_merged", "queue_merged", "merged_locally", "salvage_accepted"]);

// The rows that end an attempt; a verdict is the row that blocks the task
// beside one, and an operator_stop that only asks says no "attempt".
const endsAttempt = ({ event_type: t, raw }: RunEvent) =>
  t === "operator_stop" ? raw?.extra?.stopped === "attempt" : (t === "success" || t === "fail" || t === "timeout") && raw?.extra?.verdict !== true;

const str = (e: RunEvent, k: string) => {
  const v = e.raw?.extra?.[k];
  return typeof v === "string" ? v : "";
};

export function away(events: readonly RunEvent[], tasks: readonly Pick<Task, "id" | "status">[], since: number): Away {
  const status = new Map(tasks.map((x) => [x.id, x.status]));
  const done = new Set<string>();
  const handed = new Set<string>();
  const blocked = new Set<string>();
  const servers = new Map<string, boolean>();
  let capped = false;
  let cost = 0;
  let unpriced = 0;
  let incomplete = false;
  let end: Away["end"] = null;
  let oldest = Infinity;

  // By instant, not by spelling: a row may say Z or +00:00. One whose time does
  // not parse cannot be placed, so it counts for nothing.
  const rows = events.map((e) => [Date.parse(e.ts), e] as const).filter(([at]) => Number.isFinite(at));
  rows.sort((a, b) => a[0] - b[0]);
  for (const [at, e] of rows) {
    oldest = Math.min(oldest, at);
    if (at <= since) continue;
    const id = e.task_id ?? "";
    if (status.get(id) === "done" && FINISHING.has(e.event_type)) done.add(id);
    if (status.get(id) === "blocked") blocked.add(id);
    if (endsAttempt(e)) {
      // priced_usd and unpriced are the server's, by the metrics' own rule.
      // A row with neither is an older one: its bill counts, when it has one.
      const x = e.raw?.extra;
      const c = x?.priced_usd ?? x?.cost_usd;
      if (x?.unpriced === true) unpriced++;
      else if (typeof c === "number" && Number.isFinite(c) && (c > 0 || x?.priced_usd === 0)) cost += c;
      else incomplete = true;
    }
    switch (e.event_type) {
      case "escalate": {
        // No cause: a row from before hand-overs. "attempt": the third try.
        const cause = str(e, "cause");
        if (cause && cause !== "attempt" && id) handed.add(id);
        break;
      }
      case "route_paused":
      case "route_resumed": {
        const server = str(e, "server");
        if (server) servers.set(server, e.event_type === "route_resumed");
        break;
      }
      case "handover_capped":
        capped = true;
        break;
      case "run_ended":
        end = { reason: str(e, "reason") };
        break;
    }
  }

  return {
    done: [...done],
    handed: [...handed],
    blocked: [...blocked],
    servers: [...servers].map(([server, back]) => ({ server, back })),
    capped,
    ...(cost > 0 && { cost }),
    ...(unpriced > 0 && { unpriced }),
    ...(incomplete && { incomplete }),
    end,
    partial: events.length >= EVENTS_LIMIT && !(oldest <= since),
  };
}
