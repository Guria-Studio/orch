// The config keys the Settings forms edit, by section, in order: the
// dashboard's System › Settings and the desktop's project panel show the same
// ones. Everything else in config.yaml is edited in the file.
export const SETTINGS_SECTIONS: { id: string; keys: string[] }[] = [
  { id: "proyecto", keys: ["spec_root", "dashboard.language"] },
  { id: "ejecucion", keys: ["concurrency.global_max", "dispatch.worktree_mode", "dispatch.base_branch", "dispatch.worktree_setup", "dispatch.tdd"] },
  { id: "reintentos", keys: ["retry.max_attempts", "retry.backoff_seconds", "retry.rate_limit_backoff_seconds"] },
  { id: "verify", keys: ["verify.enabled", "verify.review", "verify.reviewer", "verify.app.start"] },
  { id: "hallazgos", keys: ["report_findings.enabled"] },
  { id: "presupuesto", keys: ["budget.per_dispatch_usd", "budgets_preset"] },
  { id: "notificaciones", keys: ["notifications.slack_webhook", "notifications.budget_alerts", "notifications.budget_alert_pct"] },
  { id: "tunel", keys: ["tunnel.enabled", "tunnel.url_parse_timeout_s"] },
  { id: "telemetria", keys: ["telemetry.enabled"] },
]

/** A credential the server only reports as set: its field starts empty. */
export const MASKED = "(set)"

// What Save sends: the drafted values that differ from the config. A
// credential reads MASKED and its field starts empty, so it is sent only when
// something was typed into it.
export function changedValues(draft: Record<string, string>, values: Map<string, string>): Record<string, string> {
  return Object.fromEntries(Object.entries(draft).filter(([k, v]) => v !== values.get(k) && !(v === "" && values.get(k) === MASKED)))
}
