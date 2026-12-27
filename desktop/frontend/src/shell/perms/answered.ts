import type { Group, Item, Perms, Unapproved } from "../../claudePerms";

/** An item's own text: the rule, or the setting with its value. */
export const textOf = (r: Pick<Item, "rule" | "key" | "value">) => r.rule ?? `${r.key ?? ""}: ${r.value ?? ""}`;
/** What orch cannot stop: said, never asked for. */
export const informs = (r: Unapproved) => !r.approvable && r.reason === "claude_reads_it";

// What the person has already answered on the card before a run, by allowing or
// by starting without: a personal preference of this window, per project
// folder, by group id and rule text.

export type Answered = { groups: Record<string, string[]>; found: string[] };

const keyOf = (root: string) => `orch.perms.answered:${root}`;

/** null when the preference cannot be read: then nothing is asked. */
export function readAnswered(root: string): Answered | null {
  try {
    const v = JSON.parse(window.localStorage.getItem(keyOf(root)) ?? "{}") as Partial<Answered> | null;
    return { groups: { ...v?.groups }, found: [...(v?.found ?? [])] };
  } catch {
    return null;
  }
}

function write(root: string, value: Answered): boolean {
  try {
    window.localStorage.setItem(keyOf(root), JSON.stringify(value));
    return true;
  } catch {
    return false;
  }
}

/** The answers, or null when they cannot be read or kept: an answer that could not be remembered is not asked for. */
export function usableAnswered(root: string): Answered | null {
  const read = readAnswered(root);
  return read && write(root, read) ? read : null;
}

/** Records everything the card showed. */
export function recordAnswered(root: string, shown: Perms) {
  const value = readAnswered(root);
  if (!value) return;
  for (const g of shown.groups) value.groups[g.id] = [...new Set([...(value.groups[g.id] ?? []), ...g.rules.map((r) => r.rule)])];
  value.found = [...new Set([...value.found, ...shown.unapproved.map(textOf)])];
  write(root, value);
}

const answeredIn = (a: Answered, g: Group, rule: string) => !!a.groups[g.id]?.includes(rule);

/** Only what has not been answered yet. */
export function unanswered(perms: Perms, a: Answered): Perms {
  return {
    ...perms,
    groups: perms.groups.map((g) => ({ ...g, rules: g.rules.filter((r) => !answeredIn(a, g, r.rule)) })).filter((g) => g.rules.length),
    unapproved: perms.unapproved.filter((r) => !a.found.includes(textOf(r))),
  };
}

/** How many of the answered ones are still not allowed. */
export function skippedCount(perms: Perms, a: Answered): number {
  const rules = new Set(perms.groups.flatMap((g) => g.rules.filter((r) => answeredIn(a, g, r.rule)).map((r) => r.rule)));
  for (const r of perms.unapproved) if (!informs(r) && a.found.includes(textOf(r))) rules.add(textOf(r));
  return rules.size;
}
