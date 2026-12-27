import type { Item, Perms, Risk, Rule } from "../../claudePerms";
import { informs, textOf } from "./answered";

// The one list a person ticks: what the project's files already ask for, then
// what is missing, each thing once. Risk is the engine's.

/** 0 comes ticked, 1 is the person's to decide, 2 is risky: so is a value we do not know. */
export const level = (risk: Risk): 0 | 1 | 2 => (risk === "recommended" ? 0 : risk === "decide" ? 1 : 2);

export type Row = {
  key: string;
  id: string; // what approving sends
  ids: string[]; // what leaving it out sends
  item: Item;
  found: boolean; // already in the project's files
  approvable: boolean;
  level: 0 | 1 | 2; // a setting, and what is never allowed, are with the risky
  reason?: string;
  unblockable?: boolean;
  examples?: string[];
  blocked_by?: string;
};

export function ruleRow(r: Rule): Row {
  const item: Item = { id: r.id, kind: "rule", rule: r.rule, action: r.action, risk: r.risk, group: r.group };
  return { key: r.rule, id: r.id, ids: [r.id], item, found: false, approvable: true, level: level(r.risk), examples: r.examples, blocked_by: r.blocked_by };
}

export function rowsOf(perms: Perms): Row[] {
  const rows = new Map<string, Row>();
  for (const r of perms.unapproved) {
    if (informs(r)) continue;
    rows.set(textOf(r), { key: textOf(r), id: r.id, ids: [r.id], item: r, found: true, approvable: r.approvable, level: !r.approvable || r.kind === "setting" ? 2 : level(r.risk), reason: r.reason, unblockable: r.unblockable });
  }
  for (const r of perms.groups.flatMap((g) => g.rules)) {
    const there = rows.get(r.rule);
    if (!there) rows.set(r.rule, ruleRow(r));
    else {
      if (!there.ids.includes(r.id)) there.ids.push(r.id);
      there.level = Math.max(there.level, level(r.risk)) as Row["level"];
      there.blocked_by ??= r.blocked_by;
    }
  }
  return [...rows.values()].sort((a, b) => a.level - b.level);
}

/** The refused calls a rule is for: the engine's examples, else those that name its program. */
export function commandsOf(rule: string, examples: readonly string[] | undefined, calls: readonly string[]): readonly string[] {
  if (examples?.length) return examples;
  const program = /^Bash\((.*?)(?::\*| \*)?\)$/s.exec(rule)?.[1];
  return calls.filter((c) => (program ? c === `Bash(${program})` || c.startsWith(`Bash(${program} `) : c === rule || c.startsWith(`${rule}(`)));
}
