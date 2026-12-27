import { useEffect, useId, useState } from "react";
import { Servers as ServersApi } from "../../../bindings/github.com/Guria-Studio/orch/desktop";
import { visible } from "../../agentTrust";
import type { AcpAgent } from "../../claudePerms";
import { copyText } from "../../clipboard";
import { hostLabel, parseRoot } from "../../hosts";
import { useT, type MessageKey } from "../../i18n";
import type { ServerInfo } from "../../servers";
import { button, RiskBadge } from "./parts";

// One line per agent that works through ACP (internal/acpgate): orch allows all
// it asks, so it is risky, never ticked beforehand, and apart from the claude
// rules. The project's files choose the command, so it is on screen whole before
// anyone ticks. A server's agent is approved there.

// Longer than this, the command scrolls in its box and says how long it is.
const LONG = 400;

// The causes the engine names; any other is said in its own words.
const CAUSES = ["program_not_found", "project_file", "file_unreadable", "config_unreadable", "no_fixed_version", "unverifiable_command", "command_empty", "unknown_agent", "no_distribution", "invalid_agent"];

const quoted = (path: string) => `'${path.split("'").join(`'\\''`)}'`;

function useServerName(host: string) {
  const [servers, setServers] = useState<ServerInfo[]>([]);
  useEffect(() => {
    if (host === "local") return;
    let here = true;
    void Promise.resolve(ServersApi.List()).then(
      (list) => here && setServers((list ?? []) as ServerInfo[]),
      () => {},
    );
    return () => {
      here = false;
    };
  }, [host]);
  return hostLabel(host, servers);
}

// A command to run on the server, with the folder it is for.
function Command({ text, label }: { text: string; label: string }) {
  const t = useT();
  const [copied, setCopied] = useState(false);
  return (
    <div className="flex flex-wrap items-center gap-2">
      <code className="min-w-0 rounded border border-line bg-bg px-1.5 py-0.5 font-mono text-2xs break-all whitespace-pre-wrap select-all">{visible(text)}</code>
      {/* A command that hides characters is not one to paste. */}
      {visible(text) === text && (
        <button type="button" aria-label={label} onClick={() => void copyText(text).then(() => setCopied(true), () => {})} className={button}>
          {t(copied ? "perms.acp.copied" : "perms.acp.copy")}
        </button>
      )}
    </div>
  );
}

type Props = {
  agent: AcpAgent;
  root: string;
  above?: boolean; // a list of claude permissions is over it
  run?: boolean; // in the card before a run
  changed?: boolean; // its command is not the one that was read
  disabled?: boolean;
  checked?: boolean; // a box in the card before a run
  onToggle?: () => void;
  onApprove?: () => void; // a button in the settings
  onRevoke?: () => void;
};

export function AcpRow({ agent, root, above, run, changed, disabled, checked, onToggle, onApprove, onRevoke }: Props) {
  const t = useT();
  const [open, setOpen] = useState(false);
  const { host, path } = parseRoot(root);
  const local = host === "local";
  const server = useServerName(host);
  const who = visible(agent.agent);
  const what = t("perms.acp.name", { agent: who });
  // The engine's sentence is said in our words above; one we do not know is
  // shown as sent, under Details.
  const known = `Let ${agent.agent}, run with \`${agent.command}\`, work on this project. It connects through ACP: orch allows everything it asks for, including what you refused for claude.`;
  const unrouted = agent.sentence === `${known} No task is routed to it: a run can reach it by escalation, failover or handover_to.`;
  const unknown = !unrouted && agent.sentence !== known;
  const id = useId();
  const command = visible(agent.command);
  const long = command.length > LONG;
  const can = !agent.approved && !agent.problem;
  const boxed = can && local && !!onToggle;
  const left = !agent.approved && !!agent.left;
  const waiting = agent.blocked_tasks.length;
  // Not ticked, a run records it as left: said before the press.
  const willWait = run && local && can && !left && !checked;
  const cause = agent.problem_code ?? "";
  const params = Object.fromEntries(Object.entries(agent.problem_params ?? {}).map(([k, v]) => [k, visible(String(v))]));
  const onServer = (line: string) => `cd ${quoted(path)} && ${line}`;
  const small = "shrink-0 text-3xs text-muted-fg underline underline-offset-2 hover:text-fg";
  return (
    <li className="space-y-0.5 [overflow-wrap:anywhere]">
      {changed && (
        <p role="status" className="text-amber-300">
          {t("perms.acp.changed")}
        </p>
      )}
      <div className="flex min-w-0 flex-wrap items-center gap-2">
        {boxed ? (
          <label className="flex min-w-0 flex-1 basis-40 items-center gap-2">
            <input type="checkbox" className="size-3 shrink-0" name={agent.agent} checked={!!checked} disabled={disabled} onChange={onToggle} aria-describedby={command ? id : undefined} />
            <span className="min-w-0">{what}</span>
          </label>
        ) : (
          <span className="min-w-0 flex-1 basis-40">{what}</span>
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
      {/* Under the words of the first line, not under its box. */}
      <div className={`space-y-0.5 ${boxed ? "pl-5" : ""}`}>
        <p>{t(above ? "perms.acp.unlimited_above" : "perms.acp.unlimited")}</p>
        {unrouted && <p className="text-muted-fg">{t("perms.acp.unrouted")}</p>}
        {command && (
          <>
            <code id={id} tabIndex={long ? 0 : undefined} className={`block rounded border border-line bg-bg px-1.5 py-0.5 font-mono text-2xs break-all whitespace-pre-wrap select-text ${long ? "max-h-24 overflow-auto" : ""}`}>
              {command}
            </code>
            {long && <p className="text-amber-300">{t("perms.acp.long", { count: command.length })}</p>}
          </>
        )}
        {agent.may_run_project_files && <p className="text-amber-300">{t("perms.acp.may_run")}</p>}
        {left && <p>{t("perms.acp.left")}</p>}
        {!left && willWait && <p className="text-muted-fg">{waiting ? t("perms.acp.will_wait_tasks", { count: waiting, agent: who }) : t("perms.acp.will_wait", { agent: who })}</p>}
        {!left && !willWait && waiting > 0 && <p className="text-muted-fg">{t("perms.acp.waiting", { count: waiting })}</p>}
        {agent.problem && <p className="text-amber-300">{CAUSES.includes(cause) ? t(`perms.acp.problem.${cause}` as MessageKey, params) : visible(agent.problem)}</p>}
        {!local && !agent.approved && (can || run) && (
          <>
            {can && (
              <>
                <p className="text-muted-fg">{t("perms.acp.server", { server, folder: visible(path) })}</p>
                <Command text={onServer(agent.approve_command)} label={t("perms.acp.copy_one", { agent: who })} />
              </>
            )}
            {run && !left && (
              <>
                <p className="text-muted-fg">{t("perms.acp.server_leave", { agent: who })}</p>
                <Command text={onServer(`${agent.approve_command} --leave`)} label={t("perms.acp.copy_leave", { agent: who })} />
              </>
            )}
          </>
        )}
        {open && (
          <div className="space-y-0.5 text-muted-fg">
            <p>{t("perms.acp.via")}</p>
            {unknown && agent.sentence && <p>{visible(agent.sentence)}</p>}
            <p>{t("perms.acp.limits")}</p>
          </div>
        )}
      </div>
    </li>
  );
}
