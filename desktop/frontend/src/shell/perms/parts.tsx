import { useId, useState } from "react";
import { visible } from "../../agentTrust";
import { actionMessage, SETTINGS, type Group, type Item, type Problem, type Risk, type Rule } from "../../claudePerms";
import { codedText } from "../../coded";
import { fmt, hasKey, useLanguage, useT, type MessageKey } from "../../i18n";
import { textOf } from "./answered";
import { flagged, leftKey, noteOf, READS_OUTSIDE, SHOWS_CONTENTS } from "./rows";
import "../../i18n/perms";

// The pieces the permission cards share: rules in plain words, their exact
// text on request (nothing in it can hide or reorder characters: visible()),
// and the grouped choice.

export const button = "rounded-md border border-line-strong px-2.5 py-1 text-xs hover:bg-white/8 disabled:opacity-50";
export const primary = "rounded-md bg-accent px-2.5 py-1 text-xs font-medium text-white hover:bg-accent/90 disabled:opacity-50";

const RISK: Record<Risk, string> = {
  recommended: "border-emerald-500/40 text-emerald-300",
  decide: "border-amber-500/40 text-amber-300",
  risky: "border-red-500/50 text-red-300",
};

export function RiskBadge({ risk }: { risk: Risk }) {
  const t = useT();
  return <span className={`rounded-full border px-1.5 text-3xs ${RISK[risk] ?? RISK.risky}`}>{t(`perms.risk.${risk in RISK ? risk : "risky"}` as MessageKey)}</span>;
}

/** A rule's words, what it names shown as visible() does. */
export function useAction() {
  const t = useT();
  return (rule: Pick<Rule, "rule" | "action">) => {
    const a = actionMessage(rule);
    return t(a.key, a.vars && Object.fromEntries(Object.entries(a.vars).map(([k, v]) => [k, visible(v)])));
  };
}

export function Actions({ rules, badges, nameOf }: { rules: readonly Rule[]; badges?: boolean; nameOf?: (r: Rule) => string }) {
  const t = useT();
  const own = useNames(rules.map(ruleItem));
  const name = nameOf ?? ((r: Rule) => own(ruleItem(r)));
  return (
    <ul className="space-y-0.5">
      {rules.map((r, i) => (
        <li key={i} className="break-words">
          <span className="mr-1.5">{name(r)}</span>
          {badges && r.risk === "risky" && <RiskBadge risk={r.risk} />}
          {r.at && <span className="block text-muted-fg">{t("perms.revoked.on", { date: fmt.dateTime(r.at) })}</span>}
          {r.blocked_by && <span className="block text-amber-300">{t("perms.blocked_by", { rule: visible(r.blocked_by) })}</span>}
        </li>
      ))}
    </ul>
  );
}

export function Exact({ rules }: { rules: readonly Pick<Rule, "rule">[] }) {
  const t = useT();
  return (
    <details>
      <summary className="cursor-pointer text-muted-fg hover:text-fg">{t("perms.exact")}</summary>
      <ul className="mt-1 space-y-0.5 rounded-md border border-line bg-bg p-1.5 font-mono text-2xs select-text">
        {rules.map((r, i) => (
          <li key={i} className="break-all">
            {visible(r.rule)}
          </li>
        ))}
      </ul>
    </details>
  );
}

const ruleItem = (r: Rule): Item => ({ id: r.id, kind: "rule", rule: r.rule, action: r.action, risk: r.risk, group: r.group });

/**
 * The words of each item among all that are shown together: no two read the
 * same, so one whose words repeat also says its own text.
 */
export function useNames(items: readonly Pick<Item, "kind" | "rule" | "action" | "key" | "value">[]) {
  const words = useWords();
  const said = (r: (typeof items)[number]) => visible(words(r as Item));
  const texts = new Map<string, Set<string>>();
  for (const r of items) texts.set(said(r), (texts.get(said(r)) ?? new Set()).add(textOf(r)));
  return (r: (typeof items)[number]) => {
    const name = said(r);
    return (texts.get(name)?.size ?? 0) > 1 ? `${name} (${visible(textOf(r))})` : name;
  };
}

/** A group's text: in the window's language for a group we know, else as orch sent it. */
export function useGroupText() {
  const t = useT();
  return (g: Group, part: "title" | "detail" | "warning") => {
    const sent = g[part] ?? "";
    const key = `perms.group.${g.id}.${part}`;
    // Ours by the group's id, whatever words orch has; a warning only when it sends one.
    if (hasKey(key) && (sent || part !== "warning")) return t(key as MessageKey);
    return visible(sent);
  };
}

// key tells apart two entries of one group.
export type Part = Group & { key?: string };

export function Groups({ groups, checked, onToggle, disabled, inFiles }: { groups: readonly Part[]; checked: (g: Part) => boolean; onToggle: (g: Part) => void; disabled?: boolean; inFiles?: ReadonlySet<string> }) {
  const t = useT();
  const id = useId();
  const text = useGroupText();
  const names = useNames(groups.flatMap((g) => g.rules.map(ruleItem)));
  const say = useNote();
  return (
    <ul className="space-y-2">
      {groups.map((g) => (
        <li key={g.key ?? g.id} className={`space-y-1 rounded-md border p-2 ${g.risk === "risky" ? "border-red-500/40" : "border-line"}`}>
          <label className="flex items-center gap-2 font-medium">
            <input type="checkbox" name={g.key ?? g.id} checked={checked(g)} disabled={disabled} onChange={() => onToggle(g)} className="accent-accent" aria-describedby={`${id}-${g.key ?? g.id}`} />
            <span>{text(g, "title")}</span>
            <RiskBadge risk={g.risk} />
          </label>
          <div id={`${id}-${g.key ?? g.id}`} className="space-y-1 pl-5 text-muted-fg">
            {text(g, "detail") && <p>{text(g, "detail")}</p>}
            {text(g, "warning") && <p className="text-red-300">{text(g, "warning")}</p>}
            <div className="text-fg">
              <Actions rules={g.rules} nameOf={(r) => names(ruleItem(r))} />
            </div>
            {g.rules
              .filter(flagged)
              .map((r) => (
                <p key={r.rule} className="text-amber-300 [overflow-wrap:anywhere]">
                  {say(noteOf(r) ?? "")}
                  {r.secrets && r.examples?.[0] && <span className="block font-mono text-2xs break-all text-fg select-text">{visible(r.examples[0])}</span>}
                </p>
              ))}
            {!checked(g) &&
              [...new Set(g.rules.filter((r) => inFiles?.has(r.rule)).map((r) => leftKey(r.rule)))].map((k) => (
                <p key={k} className="text-amber-300">
                  {t(k)}
                </p>
              ))}
            <Exact rules={g.rules} />
          </div>
        </li>
      ))}
    </ul>
  );
}

// The rules of a task, grouped as the project's proposal is, for the choice
// when one of them is risky: the risky groups start unchecked.


/** What orch says about the groups of rules not granted yet, on a notice: always on screen. */
export function GroupNotes({ rules, groups }: { rules: readonly Rule[]; groups: readonly Group[] }) {
  const text = useGroupText();
  return (
    <>
      {groups
        .filter((g) => rules.some((r) => !r.granted && r.group === g.id))
        .map((g) => (
          <div key={g.id}>
            {text(g, "detail") && <p className="text-muted-fg">{text(g, "detail")}</p>}
            {text(g, "warning") && <p className="text-red-300">{text(g, "warning")}</p>}
          </div>
        ))}
    </>
  );
}

/** Why nothing can be granted here. What is wrong with what was granted before is orch's own sentence. */
export function ProblemLine({ problem }: { problem: Problem }) {
  const reason = visible(problem.reason);
  const text = problem.code.startsWith("claude.settings_") || problem.code === "claude.server_unsupported" ? codedText(problem.code, { file: SETTINGS, reason }, reason) : reason;
  return <p className="text-amber-300">{text}</p>;
}

const json = (value: string): unknown => {
  try {
    return JSON.parse(value);
  } catch {
    return value;
  }
};

/** A list in the window's language: "a, b and c". */
export function useList() {
  const lang = useLanguage();
  return (parts: readonly string[]) => new Intl.ListFormat(lang, { type: "conjunction" }).format(parts);
}

const text = (v: unknown): v is string => typeof v === "string" && v !== "";

/** An item in plain words. Its parts come from the repository: show them through Cut. */
export function useWords() {
  const t = useT();
  const action = useAction();
  const list = useList();
  return (r: Pick<Item, "kind" | "rule" | "action" | "key" | "value">) => {
    if (r.kind !== "setting") return action({ rule: r.rule ?? "", action: r.action });
    // The whole key: one that only ends like these is something else.
    const key = r.key ?? "";
    const value = json(r.value ?? "");
    if (key === "permissions.additionalDirectories" && text(value)) return t("perms.setting.dirs", { dir: value });
    if (key === "permissions.defaultMode" && (value === "acceptEdits" || value === "bypassPermissions" || value === "plan")) return t(`perms.setting.mode.${value}`);
    if (key === "model" && text(value)) return t("perms.setting.model", { model: value });
    if (key === "env" && value && typeof value === "object" && !Array.isArray(value) && Object.keys(value).length) return t("perms.setting.env", { names: list(Object.keys(value)) });
    if (key === "hooks") return t("perms.setting.hooks");
    if (key === "apiKeyHelper") return t("perms.setting.key_helper");
    if (key.startsWith(".mcp.json.")) return t("perms.setting.mcp", { name: key.slice(".mcp.json.".length) });
    return t("perms.setting.other", { key });
  };
}

/** Repository text as data: hidden characters written out, a long one cut with a way to see it whole. */
export function Cut({ text, max = 80 }: { text: string; max?: number }) {
  const t = useT();
  const [open, setOpen] = useState(false);
  const all = Array.from(visible(text));
  if (all.length <= max) return <>{all.join("")}</>;
  return (
    <>
      {open ? all.join("") : `${all.slice(0, max).join("")}…`}{" "}
      <button type="button" aria-expanded={open} onClick={() => setOpen(!open)} className="text-muted-fg underline underline-offset-2 hover:text-fg">
        {t(open ? "perms.less" : "perms.more")}
      </button>
    </>
  );
}

// The engine's notes on a rule, worded here when we know them.
const NOTES: Record<string, MessageKey> = {
  "orch already runs this command to check each task": "perms.note.orch_runs",
  "the same check with other options, for example a single test": "perms.note.other_options",
  "claude may still refuse some files, even with this rule": "perms.note.may_refuse",
  "a refused command behind this rule names a file which may hold secrets or settings": "perms.note.secrets_named",
  "a refused command behind this rule may read a file which may hold secrets or settings": "perms.note.secrets_unknown",
  [READS_OUTSIDE]: "perms.note.reads_outside",
  [SHOWS_CONTENTS]: "perms.note.shows_contents",
};

export function useNote() {
  const t = useT();
  return (note: string) => (Object.prototype.hasOwnProperty.call(NOTES, note) ? t(NOTES[note]) : visible(note));
}
