import type { Item, Perms, Rule } from "../../claudePerms";
import { informs, textOf } from "./answered";

// The one list a person ticks: what the project's files already ask for, then
// what is missing, each thing once. Risk is the engine's.

export type Row = {
  key: string;
  id: string; // what approving sends
  ids: string[]; // what leaving it out sends
  item: Item;
  found: boolean; // already in the project's files
  approvable: boolean;
  apart: boolean; // risky or a setting: never pre-ticked
  reason?: string;
  unblockable?: boolean;
  examples?: string[];
  blocked_by?: string;
};

export function ruleRow(r: Rule): Row {
  const item: Item = { id: r.id, kind: "rule", rule: r.rule, action: r.action, risk: r.risk, group: r.group };
  return { key: r.rule, id: r.id, ids: [r.id], item, found: false, approvable: true, apart: r.risk === "risky", examples: r.examples, blocked_by: r.blocked_by };
}

export function rowsOf(perms: Perms): Row[] {
  const rows = new Map<string, Row>();
  for (const r of perms.unapproved) {
    if (informs(r)) continue;
    rows.set(textOf(r), { key: textOf(r), id: r.id, ids: [r.id], item: r, found: true, approvable: r.approvable, apart: !r.approvable || r.kind === "setting" || r.risk === "risky", reason: r.reason, unblockable: r.unblockable });
  }
  for (const r of perms.groups.flatMap((g) => g.rules)) {
    const there = rows.get(r.rule);
    if (!there) rows.set(r.rule, ruleRow(r));
    else {
      if (!there.ids.includes(r.id)) there.ids.push(r.id);
      there.apart ||= r.risk === "risky";
      there.blocked_by ??= r.blocked_by;
    }
  }
  const all = [...rows.values()];
  return [...all.filter((r) => !r.apart), ...all.filter((r) => r.apart)];
}
