import { type Item, type Perms, type Risk, type Rule } from "../../claudePerms";
import { ident, informs, textOf } from "./answered";

// The one list a person ticks: what the project's files already ask for, then
// what is missing, each thing once. Risk is the engine's.

/** 0 comes ticked, 1 is the person's to decide, 2 is risky: so is a value we do not know. */
export const level = (risk: Risk): 0 | 1 | 2 => (risk === "recommended" ? 0 : risk === "decide" ? 1 : 2);

/** A rule for a file: what a refused call gets, and it never comes ticked. */
export const isFileRule = (rule = "") => /^(Read|Edit)\(/.test(rule);

/** Why a rule for a program that reads what files hold is not ticked, as the engine words it. */
export const READS_OUTSIDE = "it also lets the agents read files outside this project";
export const SHOWS_CONTENTS = "it shows what files hold, past versions included";
const ORCH_RUNS = "orch already runs this command to check each task";

// The engine's list, kept here too: an older orch calls these recommended.
const CONTENTS = /^Bash\((?:(cat|head|tail|grep|diff|cmp|cut|jq|column|comm|nl)|git (diff|show|log|blame))[ :)]/;

/**
 * A rule no dialog ticks: one for a file, one from a refused command which
 * reaches secrets, or one for a program that reads what files hold (unless
 * orch already runs that very command, or the project's files already hold it:
 * leaving that one forbids the program). An orch from before `secrets` judged
 * none, so there it is any rule for a command that was refused.
 */
export const isHeld = (r: { rule?: string; secrets?: string; asked?: number; note?: string }, inFiles = false) =>
  isFileRule(r.rule) || (!inFiles && (r.note === READS_OUTSIDE || r.note === SHOWS_CONTENTS || (CONTENTS.test(r.rule ?? "") && r.note !== ORCH_RUNS))) || (r.secrets === undefined ? (r.asked ?? 0) > 0 && /^Bash\(/.test(r.rule ?? "") : r.secrets !== "");

/** The rules the project's files hold that wait and may be approved. */
export const inFilesOf = (perms: Perms) => new Set(perms.unapproved.filter((r) => r.approvable && !r.reason && r.rule).map((r) => r.rule!));

/** What to say of a line of the project's files left unticked: it is forbidden. */
export const leftKey = (rule = "") => (/^Bash\(.*(:\*| \*)\)$/s.test(rule) ? "perms.row.left_program" : "perms.row.left_rule");

/** A rule's note: the engine's, else why a content-reading rule is not ticked. */
export const noteOf = (r: { rule?: string; note?: string }) => {
  const found = /(:\*| \*)\)$/.test(r.rule ?? "") ? CONTENTS.exec(r.rule ?? "") : null;
  return r.note || (found ? (found[1] ? READS_OUTSIDE : SHOWS_CONTENTS) : undefined);
};

/** Whether the note is said on the row itself, not behind Details. */
export const flagged = (r: { rule?: string; secrets?: string; note?: string }) => !!r.secrets || noteOf(r) === READS_OUTSIDE || noteOf(r) === SHOWS_CONTENTS;

export type Row = {
  key: string; // of this line alone
  id: string; // what a decision sends
  item: Item;
  found: boolean; // already in the project's files
  approvable: boolean;
  level: 0 | 1 | 2; // a setting, and what is never allowed, are with the risky
  reason?: string;
  unblockable?: boolean;
  examples?: string[];
  blocked_by?: string;
  note?: string;
  at?: string; // when it was taken back
  flagged?: boolean; // its note and command are said on the row
};

export function ruleRow(r: Rule, inFiles = false): Row {
  const item: Item = { id: r.id, kind: "rule", rule: r.rule, action: r.action, risk: r.risk, group: r.group };
  return { key: ident(item), id: r.id, item, found: false, approvable: true, level: levelOf(r, inFiles), at: r.at, examples: r.examples, blocked_by: r.blocked_by, note: noteOf(r), flagged: flagged(r) };
}

// What was taken back is never pre-ticked, whatever its risk.
const levelOf = (r: { risk: Risk; group: string; rule?: string; secrets?: string; asked?: number; note?: string }, inFiles: boolean) =>
  level(r.risk) === 0 && (r.group === "revoked" || isHeld(r, inFiles)) ? 1 : level(r.risk);

// The ids that name more than one thing: a decision could not say which.
function sharedIds(perms: Perms): Set<string> {
  const first = new Map<string, string>();
  const shared = new Set<string>();
  for (const item of [...perms.unapproved, ...perms.approved, ...perms.groups.flatMap((g) => g.rules)]) {
    const is = JSON.stringify(["kind" in item ? item.kind : "rule", textOf(item)]);
    if ((first.get(item.id) ?? is) !== is) shared.add(item.id);
    first.set(item.id, is);
  }
  return shared;
}

/** The rows of what is shown; all is everything read, to see which ids are shared. */
export function rowsOf(perms: Perms, all: Perms = perms): Row[] {
  const rows: Row[] = [];
  for (const r of perms.unapproved) {
    if (informs(r)) continue;
    rows.push({ key: ident(r), id: r.id, item: r, found: true, approvable: r.approvable && !r.reason, at: r.at, level: !r.approvable || r.reason || r.kind === "setting" ? 2 : levelOf(r, true), reason: r.reason, unblockable: r.unblockable, note: noteOf(r), flagged: flagged(r), examples: r.example ? [r.example] : undefined });
  }
  // What is missing is often what the files already ask for: one line then.
  const inFiles = inFilesOf(perms);
  for (const r of perms.groups.flatMap((g) => g.rules)) {
    const add = ruleRow(r, inFiles.has(r.rule));
    const there = rows.find((x) => x.found && x.key === add.key);
    if (!there) rows.push(add);
    else {
      there.level = Math.max(there.level, add.level) as Row["level"];
      there.blocked_by ??= r.blocked_by;
      there.note ??= r.note;
      there.flagged ||= add.flagged;
      there.examples ??= r.examples;
      there.at ??= r.at;
    }
  }
  const shared = sharedIds(all);
  const seen = new Map<string, number>();
  for (const row of rows) {
    const reason = !row.id ? "no_id" : shared.has(row.id) ? "shared_id" : "";
    if (reason) Object.assign(row, { approvable: false, level: 2, reason });
    const n = seen.get(row.key) ?? 0;
    seen.set(row.key, n + 1);
    if (n) row.key += `#${n}`;
  }
  return rows.sort((a, b) => a.level - b.level);
}

/** The refused calls a rule is for: the engine's examples, else those that name its program. */
export function commandsOf(rule: string, examples: readonly string[] | undefined, calls: readonly string[]): readonly string[] {
  if (examples?.length) return examples;
  const program = /^Bash\((.*?)(?::\*| \*)?\)$/s.exec(rule)?.[1];
  return calls.filter((c) => (program ? c === `Bash(${program})` || c.startsWith(`Bash(${program} `) : c === rule || c.startsWith(`${rule}(`)));
}
