import { useState } from "react";
import { visible } from "../../agentTrust";
import { fmt, hasKey, useT, type MessageKey } from "../../i18n";
import { textOf } from "./answered";
import { RiskBadge, useNames, useNote } from "./parts";
import { leftKey, type Row } from "./rows";

// One line per thing: a checkbox with its plain name, what tells it apart, and
// the rest behind Details.

// The reasons that will never be approved anywhere; any other is only "not here".
const NEVER = new Set(["skips_permissions", "names_no_program", "hidden_characters"]);

export const reasonKey = (reason = ""): MessageKey => {
  const key = `perms.reason.${reason}`;
  return hasKey(key) ? (key as MessageKey) : "perms.reason.other";
};

type Props = { denies?: boolean; nameOf?: (r: Row) => string; rows: readonly Row[]; ticked: (r: Row) => boolean; onToggle: (r: Row) => void; disabled?: boolean; commands?: (r: Row) => readonly string[] };

export function RowList({ rows, ticked, onToggle, disabled, commands, nameOf, denies = true }: Props) {
  const own = useNames(rows.map((r) => r.item));
  return (
    <ul className="space-y-1">
      {rows.map((r) => (
        <Line key={r.key} row={r} name={nameOf?.(r) ?? own(r.item)} ticked={ticked(r)} onToggle={() => onToggle(r)} disabled={disabled} commands={commands?.(r)} denies={denies} />
      ))}
    </ul>
  );
}

function Line({ row, name, ticked, onToggle, disabled, commands, denies }: { denies: boolean; row: Row; name: string; ticked: boolean; onToggle: () => void; disabled?: boolean; commands?: readonly string[] }) {
  const t = useT();
  const say = useNote();
  const [open, setOpen] = useState(false);
  const note = "shrink-0 text-3xs text-muted-fg";
  return (
    <li>
      <div className="flex min-w-0 items-center gap-2">
        <label className="flex min-w-0 flex-1 items-center gap-2">
          <input type="checkbox" name={textOf(row.item)} checked={ticked} disabled={disabled || !row.approvable} onChange={onToggle} />
          {/* A risky one is read whole: what makes it risky may be at its end. */}
          <span className={row.level === 2 ? "min-w-0 [overflow-wrap:anywhere]" : "truncate"}>{name}</span>
        </label>
        {!row.approvable && <span className="shrink-0 text-3xs text-amber-300">{t(NEVER.has(row.reason ?? "") ? "perms.row.never" : "perms.row.not_here")}</span>}
        {row.unblockable && <span className="shrink-0 text-3xs text-amber-300">{t("perms.row.unblockable")}</span>}
        {row.found && <span className={note}>{t("perms.row.found")}</span>}
        {row.level === 2 && <RiskBadge risk="risky" />}
        <button type="button" aria-expanded={open} aria-label={t("perms.row.details_of", { what: name })} onClick={() => setOpen(!open)} className={`${note} underline underline-offset-2 hover:text-fg`}>
          {t("perms.row.details")}
        </button>
      </div>
      {row.item.group === "checks" && <p className="ml-6 text-muted-fg">{t("perms.checks.edits")}</p>}
      {row.at && <p className="ml-6 text-muted-fg">{t("perms.revoked.on", { date: fmt.dateTime(row.at) })}</p>}
      {row.flagged && row.note && <p className="ml-6 text-amber-300">{say(row.note)}</p>}
      {row.flagged && !commands && row.examples?.[0] && <p className="ml-6 font-mono text-2xs break-all select-text">{visible(row.examples[0])}</p>}
      {denies && row.found && row.item.kind === "rule" && !ticked && !row.unblockable && <p className="ml-6 text-amber-300">{t(leftKey(row.item.rule))}</p>}
      {commands?.map((c, i) => (
        <p key={i} className="ml-6 font-mono text-2xs break-all select-text">
          {visible(c)}
        </p>
      ))}
      {open && (
        <div className="ml-6 space-y-0.5 text-muted-fg [overflow-wrap:anywhere]">
          <p>{name}</p>
          <p className="rounded border border-line bg-bg px-1.5 py-0.5 font-mono text-2xs text-fg select-text">{visible(textOf(row.item))}</p>
          {row.examples?.map((e, i) => (
            <p key={i} className="font-mono text-2xs">
              {visible(e)}
            </p>
          ))}
          {row.note && !row.flagged && <p>{say(row.note)}</p>}
          {row.blocked_by && <p className="text-amber-300">{t("perms.blocked_by", { rule: visible(row.blocked_by) })}</p>}
          {!row.approvable && <p>{t(reasonKey(row.reason))}</p>}
          {row.unblockable && <p>{t("perms.found.unblockable")}</p>}
        </div>
      )}
    </li>
  );
}
