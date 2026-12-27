import { useId } from "react";
import { visible } from "../../agentTrust";
import { actionMessage, SETTINGS, type Group, type Problem, type Risk, type Rule } from "../../claudePerms";
import { codedText } from "../../coded";
import { hasKey, useT, type MessageKey } from "../../i18n";
import "../../i18n/perms";
import { en } from "../../i18n/parts/perms";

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

export function Actions({ rules, badges }: { rules: readonly Rule[]; badges?: boolean }) {
  const t = useT();
  const action = useAction();
  return (
    <ul className="space-y-0.5">
      {rules.map((r) => (
        <li key={r.rule} className="break-words">
          <span className="mr-1.5">{action(r)}</span>
          {badges && r.risk === "risky" && <RiskBadge risk={r.risk} />}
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
        {rules.map((r) => (
          <li key={r.rule} className="break-all">
            {visible(r.rule)}
          </li>
        ))}
      </ul>
    </details>
  );
}

/** A group's text: in the window's language while orch says what we translated, else as orch sent it. */
export function useGroupText() {
  const t = useT();
  return (g: Group, part: "title" | "detail" | "warning") => {
    const sent = g[part] ?? "";
    const key = `perms.group.${g.id}.${part}`;
    const known = hasKey(key) && (en as Record<string, unknown>)[key] === sent;
    if (known || (!sent && part === "title" && hasKey(key))) return t(key as MessageKey);
    return visible(sent);
  };
}

export function Groups({ groups, checked, onToggle, disabled }: { groups: readonly Group[]; checked: (g: Group) => boolean; onToggle: (g: Group) => void; disabled?: boolean }) {
  const id = useId();
  const text = useGroupText();
  return (
    <ul className="space-y-2">
      {groups.map((g) => (
        <li key={g.id} className={`space-y-1 rounded-md border p-2 ${g.risk === "risky" ? "border-red-500/40" : "border-line"}`}>
          <label className="flex items-center gap-2 font-medium">
            <input type="checkbox" name={g.id} checked={checked(g)} disabled={disabled} onChange={() => onToggle(g)} className="accent-accent" aria-describedby={`${id}-${g.id}`} />
            <span>{text(g, "title")}</span>
            <RiskBadge risk={g.risk} />
          </label>
          <div id={`${id}-${g.id}`} className="space-y-1 pl-5 text-muted-fg">
            {text(g, "detail") && <p>{text(g, "detail")}</p>}
            {text(g, "warning") && <p className="text-red-300">{text(g, "warning")}</p>}
            <div className="text-fg">
              <Actions rules={g.rules} />
            </div>
            <Exact rules={g.rules} />
          </div>
        </li>
      ))}
    </ul>
  );
}

// The rules of a task, grouped as the project's proposal is, for the choice
// when one of them is risky: the risky groups start unchecked.
const ORDER = ["read", "project", "web", "other", "delete", "outside"];

export function groupRules(rules: readonly Rule[], sent: readonly Group[]): Group[] {
  const ids = [...new Set(rules.map((r) => r.group))].sort((a, b) => ORDER.indexOf(a) - ORDER.indexOf(b));
  return ids.map((id) => {
    const mine = rules.filter((r) => r.group === id);
    const risk = mine[0].risk;
    const g = sent.find((x) => x.id === id);
    return { id, title: g?.title ?? "", detail: g?.detail ?? "", warning: g?.warning, risk, checked: risk !== "risky", rules: mine };
  });
}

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
  const text = problem.code.startsWith("claude.settings_") ? codedText(problem.code, { file: SETTINGS, reason }, reason) : reason;
  return <p className="text-amber-300">{text}</p>;
}
