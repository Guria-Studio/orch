// What the Skills view filters and counts, kept apart from the view so it is
// testable without a window.
import { getLocale, hasKey, t } from "../i18n";

export type Source = "orch" | "claude" | "codex" | "agents";
export type SourceFilter = "all" | Source;
export const SOURCES: Source[] = ["orch", "claude", "codex", "agents"];

export type SkillLike = { name: string; source: string; description: string };

const fold = (s: string) => s.normalize("NFD").replace(/[\u0300-\u036f]/g, "").toLowerCase();

// Rows of the chosen source whose name or description holds every word typed.
export function filterSkills<T extends SkillLike>(rows: T[], source: SourceFilter, query: string): T[] {
  const words = fold(query).split(/\s+/).filter(Boolean);
  return rows.filter((r) => {
    if (source !== "all" && r.source !== source) return false;
    const hay = fold(`${r.name} ${r.description}`);
    return words.every((w) => hay.includes(w));
  });
}

export function countBySource(rows: SkillLike[]): Record<SourceFilter, number> {
  const n: Record<SourceFilter, number> = { all: rows.length, orch: 0, claude: 0, codex: 0, agents: 0 };
  for (const r of rows) if (r.source in n) n[r.source as Source]++;
  return n;
}

// "2.0 KB" / "2,0 KB": one decimal, written the language's way.
export function formatSize(bytes: number): string {
  const one = (n: number) => new Intl.NumberFormat(getLocale(), { minimumFractionDigits: 1, maximumFractionDigits: 1, useGrouping: false }).format(n);
  if (bytes < 1024) return `${bytes} B`;
  if (bytes < 1024 * 1024) return `${one(bytes / 1024)} KB`;
  return `${one(bytes / 1024 / 1024)} MB`;
}

// A target's state ("current", "missing", "different"); an unknown one as sent.
export function stateLabel(state: string): string {
  const key = `skills.state.${state}`;
  return hasKey(key) ? t(key) : state;
}

// What Skills.Install did; an unknown state as sent.
export function installMessage(r: { state: string; target: string; path: string; name: string }): string {
  const key = `skills.result.${r.state}`;
  return ["installed", "updated", "unchanged", "exists", "reserved"].includes(r.state) && hasKey(key) ? t(key, { target: r.target, path: r.path, name: r.name }) : r.state;
}
