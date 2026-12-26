import type { Handover } from "./api";
import { fmt, t } from "./i18n";

// Which model a screen says a task has, and the words for why it changed.

const CAUSES = ["verify", "failed", "timeout", "stalled", "looping", "ci"] as const;

// model is the route that has the task now; note is null when that is the one
// in tasks.json. A field a server leaves out or sends odd is not said.
export function shownModel(x: { model: string; handover?: Handover | null }): { model: string; note: string | null } {
  const h = x.handover;
  if (!h?.to) return { model: x.model, note: null };
  const why = t(`tasks.handover.why.${CAUSES.find((c) => c === h.cause) ?? "other"}`);
  const vars = { from: h.from || x.model, why };
  const time = typeof h.after_s === "number" && h.after_s > 0 ? fmt.duration(h.after_s * 1000) : undefined;
  return { model: h.to, note: time ? t("tasks.handover.line", { ...vars, time }) : t("tasks.handover.line_untimed", vars) };
}
