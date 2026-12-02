import { SETTINGS_SECTIONS } from "../../../web/src/lib/settingsSections";

export { changedValues, MASKED } from "../../../web/src/lib/settingsSections";

// /api/config/effective (internal/dashboard/settingsroutes.go): the values orch
// runs this project with, defaults included. PATCH /api/config answers the same.
export type Effective = { path: string; sections: { name: string; entries: { key: string; value: string }[] }[] | null; sources: string[] | null; warnings: string[] | null; error?: string };

// Every key the config reports, to its value as it prints it.
export function configValues(data: Effective): Map<string, string> {
  const out = new Map<string, string>();
  for (const s of data.sections ?? []) for (const e of s.entries) out.set(e.key, e.value);
  return out;
}

// The dashboard's Settings sections (web/src/lib/settingsSections.ts) with
// only the keys this config has; a section left with none is dropped.
export function editedSections(values: Map<string, string>) {
  return SETTINGS_SECTIONS.map((s) => ({ id: s.id, keys: s.keys.filter((k) => values.has(k)) })).filter((s) => s.keys.length > 0);
}

export type FieldKind = { kind: "bool" } | { kind: "number"; step: number } | { kind: "select"; options: string[] } | { kind: "text" };

// The keys with a closed list. budgets_preset names the packaged presets
// (internal/scaffold/defaults/budgets.yaml) and verify.reviewer the backends
// (internal/router: validBackends) after "" for the first one installed.
const CHOICES: Record<string, string[]> = {
  "dashboard.language": ["en", "es", "pt"],
  budgets_preset: ["conservative", "aggressive", "shared"],
  "verify.reviewer": ["", "claude", "codex", "opencode", "gemini", "agy", "muse", "pi"],
};
// Whole numbers step by 1; money by a cent; the rest are seconds or percents.
const NUMBERS: Record<string, number> = {
  "concurrency.global_max": 1,
  "retry.max_attempts": 1,
  "retry.backoff_seconds": 1,
  "retry.rate_limit_backoff_seconds": 1,
  "budget.per_dispatch_usd": 0.01,
  "notifications.budget_alert_pct": 1,
  "tunnel.url_parse_timeout_s": 1,
};

// The control a key gets. A value the list does not know (a preset the
// project defines in its own budgets.yaml) stays one of the options.
export function fieldKind(key: string, value: string): FieldKind {
  if (value === "true" || value === "false") return { kind: "bool" };
  if (key in NUMBERS) return { kind: "number", step: NUMBERS[key] };
  const options = CHOICES[key];
  if (options) return { kind: "select", options: options.includes(value) ? options : [...options, value] };
  return { kind: "text" };
}
