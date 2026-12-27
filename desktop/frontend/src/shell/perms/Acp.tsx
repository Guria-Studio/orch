import { useId, useState } from "react";
import { visible } from "../../agentTrust";
import type { AcpAgent } from "../../claudePerms";
import { copyText } from "../../clipboard";
import { useT } from "../../i18n";
import { button, RiskBadge } from "./parts";

// One line per agent that works through ACP (internal/acpgate): orch allows all
// it asks, so it is risky, never ticked beforehand, and apart from the claude
// rules. The project's files choose the command, so it is on screen whole before
// anyone ticks. A server's agent is approved there.

// Longer than this, the command scrolls in its box and says how long it is.
const LONG = 400;

type Props = {
  agent: AcpAgent;
  local: boolean;
  disabled?: boolean;
  checked?: boolean; // a box in the card before a run
  onToggle?: () => void;
  onApprove?: () => void; // a button in the settings
  onRevoke?: () => void;
};

export function AcpRow({ agent, local, disabled, checked, onToggle, onApprove, onRevoke }: Props) {
  const t = useT();
  const [open, setOpen] = useState(false);
  const [copied, setCopied] = useState(false);
  const who = visible(agent.agent);
  const what = t("perms.acp.name", { agent: who });
  // The engine's sentence in our words; one we do not know is shown as sent.
  const known = `Let ${agent.agent}, run with \`${agent.command}\`, work on this project. It connects through ACP: orch allows everything it asks for, including what you refused for claude.`;
  const unrouted = " No task is routed to it: a run can reach it by escalation, failover or handover_to.";
  const vars = { agent: who, command: visible(agent.command) };
  const sentence =
    agent.sentence === known ? t("perms.acp.sentence", vars) : agent.sentence === known + unrouted ? `${t("perms.acp.sentence", vars)} ${t("perms.acp.unrouted")}` : visible(agent.sentence);
  const id = useId();
  const command = visible(agent.command);
  const long = command.length > LONG;
  const can = !agent.approved && !agent.problem;
  const small = "shrink-0 text-3xs text-muted-fg underline underline-offset-2 hover:text-fg";
  return (
    <li className="space-y-0.5 [overflow-wrap:anywhere]">
      <div className="flex min-w-0 items-center gap-2">
        {can && local && onToggle ? (
          <label className="flex min-w-0 flex-1 items-center gap-2">
            <input type="checkbox" name={agent.agent} checked={!!checked} disabled={disabled} onChange={onToggle} aria-describedby={command ? id : undefined} />
            <span className="min-w-0">{what}</span>
          </label>
        ) : (
          <span className="min-w-0 flex-1">{what}</span>
        )}
        {!agent.approved && <RiskBadge risk="risky" />}
        <button type="button" aria-expanded={open} aria-label={t("perms.row.details_of", { what })} onClick={() => setOpen(!open)} className={small}>
          {t("perms.row.details")}
        </button>
        {can && local && onApprove && (
          <button type="button" disabled={disabled} aria-label={t("perms.acp.approve_one", { what })} onClick={onApprove} className={button}>
            {t("perms.acp.approve")}
          </button>
        )}
        {agent.approved && local && onRevoke && (
          <button type="button" disabled={disabled} aria-label={t("perms.approved.revoke_one", { what })} onClick={onRevoke} className={button}>
            {t("perms.approved.revoke")}
          </button>
        )}
      </div>
      {sentence && <p className="text-muted-fg">{sentence}</p>}
      {command && (
        <>
          <code id={id} tabIndex={long ? 0 : undefined} className={`block rounded border border-line bg-bg px-1.5 py-0.5 font-mono text-2xs break-all whitespace-pre-wrap select-text ${long ? "max-h-24 overflow-auto" : ""}`}>
            {command}
          </code>
          {long && <p className="text-amber-300">{t("perms.acp.long", { count: command.length })}</p>}
        </>
      )}
      {agent.blocked_tasks.length > 0 && <p className="text-muted-fg">{t("perms.acp.waiting", { count: agent.blocked_tasks.length })}</p>}
      {agent.problem && <p className="text-amber-300">{visible(agent.problem)}</p>}
      {can && !local && (
        <div className="flex flex-wrap items-center gap-2">
          <span className="text-muted-fg">{t("perms.acp.server")}</span>
          <code className="rounded border border-line bg-bg px-1.5 py-0.5 font-mono text-2xs select-all">{visible(agent.approve_command)}</code>
          {/* A command that hides characters is not one to paste. */}
          {visible(agent.approve_command) === agent.approve_command && (
            <button type="button" aria-label={t("perms.acp.copy_one", { agent: who })} onClick={() => void copyText(agent.approve_command).then(() => setCopied(true), () => {})} className={button}>
              {t(copied ? "perms.acp.copied" : "perms.acp.copy")}
            </button>
          )}
        </div>
      )}
      {open && <p className="text-muted-fg">{t("perms.acp.limits")}</p>}
    </li>
  );
}
