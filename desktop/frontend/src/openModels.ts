// The open models, as the dashboard serves them (GET …/api/open-models,
// internal/dashboard/openmodelsroutes.go), and what the panel works out.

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
