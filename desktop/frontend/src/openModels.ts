// The open models, as the dashboard serves them (GET …/api/open-models,
// internal/dashboard/openmodelsroutes.go), and what the panel works out.

import type { Metrics } from "./delivery";
import { fmt, t, type MessageKey } from "./i18n";

export type OpenServer = { server: string; state: string; routes: string[]; running: number; pending: number; idle_s: number | null };
export type OpenHandover = { task: string; from: string; to: string; cause: string; at: string };
export type OpenModels = { servers: OpenServer[]; handovers: OpenHandover[] };
// GET …/api/router, as far as the panel reads it.
export type RouterRoutes = { routes?: { backend?: string; cli_model?: string; task_size?: string }[] };

// An answering server with nothing to do for this long gets the warning.
export const IDLE_WARNING_S = 600;

export const hasSmallRoute = (router: RouterRoutes) => !!router.routes?.some((r) => r.task_size === "small");

export function stateKey(state: string): MessageKey | null {
  return state === "up" ? "delivery.open.up" : state === "down" ? "delivery.open.down" : null;
}

export function idleWarning(s: OpenServer): string | null {
  if (s.state !== "up" || s.running > 0 || s.idle_s === null || s.idle_s < IDLE_WARNING_S) return null;
  return t("delivery.open.idle", { time: fmt.duration(s.idle_s * 1000) ?? "" });
}

// "attempt" is the third attempt's escalation: the agent kept failing.
const CAUSES = { attempt: "failed", verify: "verify", failed: "failed", timeout: "timeout", stalled: "stalled", looping: "looping", ci: "ci" } as const;

export function causeWords(cause: string): string {
  return t(`tasks.handover.why.${Object.prototype.hasOwnProperty.call(CAUSES, cause) ? CAUSES[cause as keyof typeof CAUSES] : "other"}`);
}

// ---- does the open model pay off (/api/agent-metrics, by route) ----

// Fewer finished tasks than this say nothing about a model.
export const FEW_TASKS = 10;

export type PaysRow = {
  model: string;
  open: boolean; // a small route's model
  finished: number;
  firstTry: number | null;
  handed: number;
  // null when nothing finished, or all it would say is what has no price.
  cost: number | null;
  estimated: number; // the part of cost priced from pricing.yaml
  noPrice: boolean; // the cost is incomplete
  agentS: number | null;
  // Why the row is not to be compared, null when it is.
  note: "few" | "receives" | "no_attempt" | null;
};

// The routes, the open models first; null from an orch without the figures.
export function paysRows(metrics: Metrics, router: RouterRoutes): PaysRow[] | null {
  const routes = metrics.by_route ?? [];
  if ([metrics.total, ...routes].some((r) => r.handed_over === undefined)) return null;
  const open = new Set((router.routes ?? []).filter((r) => r.task_size === "small").map((r) => `${r.backend}/${r.cli_model}`));
  return routes
    .map((r): PaysRow => {
      const done = r.done_tasks > 0;
      const noPrice = (r.unpriced_attempts ?? 0) > 0;
      const cost = r.cost_per_finished_usd ?? 0;
      return {
        model: r.key ?? "",
        open: open.has(r.key ?? ""),
        finished: r.done_tasks,
        firstTry: done ? r.first_attempt_rate : null,
        handed: r.handed_over ?? 0,
        cost: done && !(noPrice && cost === 0) ? cost : null,
        estimated: done ? (r.estimated_per_finished_usd ?? 0) : 0,
        noPrice,
        agentS: done ? (r.agent_s_per_finished ?? 0) : null,
        note: r.tasks === 0 ? (r.attempts > 0 ? "receives" : "no_attempt") : r.done_tasks < FEW_TASKS ? "few" : null,
      };
    })
    .sort((a, b) => Number(b.open) - Number(a.open) || a.model.localeCompare(b.model));
}
