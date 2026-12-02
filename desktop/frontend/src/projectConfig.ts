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
