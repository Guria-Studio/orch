import { useRef, useState } from "react";
import { approveAcp, grant, isOwn, lostOwn, putPermissions, readPermissions, removeRules, revokeAcp, type AcpAgent, type Approved as Granted, type Item, type Perms, type Rule, type Undenied } from "../../claudePerms";
import { visible } from "../../agentTrust";
import { errorText } from "../../coded";
import { fmt, useT } from "../../i18n";
import { AcpRow, StuckAcp } from "./Acp";
import { textOf } from "./answered";
import { button, Cut, Exact, ProblemLine, useList, useNames, useWords } from "./parts";

// What was approved of the project's permissions, to revoke.

const exact = (items: readonly Item[]) => items.map((r) => ({ rule: textOf(r) }));

// One change at a time, then the list read again.
function useChange(base: string, onRead?: (perms: Perms) => void) {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const running = useRef(false);
  const show = (fresh: Perms) => {
    putPermissions(base, fresh);
    onRead?.(fresh);
  };
  const act = async (work: () => Promise<void>) => {
    if (running.current) return;
    running.current = true;
    setBusy(true);
    setError("");
    try {
      await work();
      const fresh = await readPermissions(base);
      if (fresh) show(fresh); // else what was shown stays
    } catch (err) {
      setError(errorText(err));
    } finally {
      running.current = false;
      setBusy(false);
    }
  };
  return { busy, error, act };
}

// orch's own: what goes without them, and those taken back, to give back.
export function OwnNotice({ lost, busy, onGive }: { lost: readonly Rule[]; busy: boolean; onGive: (r: Rule) => void }) {
  const t = useT();
  const words = useWords();
  const list = useList();
  const name = (r: Rule) => visible(words({ kind: "rule", rule: r.rule, action: r.action }));
  return (
    <div className="space-y-1">
      <p className="text-amber-300">{t("perms.own.warning")}</p>
      {lost.length > 0 && <p>{t("perms.own.lost", { what: list(lost.map(name)) })}</p>}
      {lost.map((r) => (
        <button key={r.id} type="button" disabled={busy || !r.id} aria-label={t("perms.own.give_back_one", { what: name(r) })} onClick={() => onGive(r)} className={`mr-1 ${button}`}>
          {lost.length > 1 ? t("perms.own.give_back_one", { what: name(r) }) : t("perms.own.give_back")}
        </button>
      ))}
    </div>
  );
}

// One taken back that claude may still have: named in words, its own text
// behind Details, never offered.
function Held({ held, what }: { held: Undenied; what: string }) {
  const t = useT();
  const [open, setOpen] = useState(false);
  return (
    <li className="text-muted-fg">
      <p>
        <span className="text-fg">{what}</span>{" "}
        <button type="button" aria-expanded={open} aria-label={t("perms.row.details_of", { what })} onClick={() => setOpen(!open)} className="text-3xs underline underline-offset-2 hover:text-fg">
          {t("perms.row.details")}
        </button>
      </p>
      {open && <p className="rounded border border-line bg-bg px-1.5 py-0.5 font-mono text-2xs text-fg select-text">{visible(held.rule)}</p>}
    </li>
  );
}

// named words the items among all the card around the list shows.
type Props = { root: string; base: string; perms: Perms; onRead?: (perms: Perms) => void; named?: (r: Item) => string };

export function Approved({ root, base, perms, onRead, named }: Props) {
  const t = useT();
  const own = useNames(perms.approved);
  const words = named ?? own;
  const { busy, error, act } = useChange(base, onRead);
  const [revoked, setRevoked] = useState(false);
  // The one just taken back: it is said under "Revoked" and not again below.
  const [gone, setGone] = useState("");
  const word = useWords();
  const { approved, problem } = perms;
  const lost = lostOwn(perms);
  const agents = perms.acp.filter((a) => a.approved);
  const { undenied } = perms;
  if (!approved.length && !agents.length && !revoked && !lost.length && !undenied.length) return null;
  // Its words as orch listed it anywhere, so that deleting still reads as deleting.
  const inWords = (u: Undenied) => {
    const known = [...perms.groups.flatMap((g) => g.rules), ...perms.unapproved, ...approved].find((r) => r.id === u.id);
    return visible(word({ kind: "rule", rule: u.rule, action: known?.action ?? "" }));
  };
  const just = revoked ? undenied.find((u) => u.id === gone) : undefined;
  const older = undenied.filter((u) => u !== just);
  const onlyHeld = undenied.length > 0 && !approved.length && !agents.length && !revoked && !lost.length;
  const drop = (a: AcpAgent) =>
    act(async () => {
      setRevoked(false);
      setGone("");
      await revokeAcp(root, a);
      setRevoked(true);
    });
  const give = (r: Rule) =>
    act(async () => {
      setRevoked(false);
      await grant(root, [{ id: r.id }]);
    });
  const revoke = (item: Granted) =>
    act(async () => {
      setRevoked(false);
      await removeRules(root, [item.id]);
      setGone(item.id);
      setRevoked(true);
    });
  const from = (via: string) => (via === "desktop" ? t("perms.approved.via.desktop") : via === "cli" ? t("perms.approved.via.cli") : via);
  return (
    <section aria-labelledby="perms-approved-title" className="min-w-0 space-y-1.5 rounded border border-line-strong px-2 py-2 [overflow-wrap:anywhere]">
      <h4 id="perms-approved-title" className="font-medium">
        {t(onlyHeld ? "perms.optional.title" : "perms.approved.title")}
      </h4>
      {(approved.length > 0 || agents.length > 0) && <p className="text-muted-fg">{t("perms.approved.body")}</p>}
      {(lost.length > 0 || approved.some(isOwn)) && <OwnNotice lost={lost} busy={busy || !!problem} onGive={(r) => void give(r)} />}
      <ul className="space-y-1.5">
        {approved.map((r, i) => (
          <li key={`${i} ${r.id}`} className="flex flex-wrap items-center gap-x-2 gap-y-1">
            <span className="min-w-0 flex-1 basis-24">
              <span className="block">
                <Cut text={words(r)} />
              </span>
              {isOwn(r) ? (
                <span className="block text-muted-fg">{t("perms.own.label")}</span>
              ) : (
                <span className="block text-muted-fg">
                  <Cut text={[r.at && fmt.dateTime(r.at), from(r.via)].filter(Boolean).join(" · ")} />
                </span>
              )}
            </span>
            <button type="button" disabled={busy || !!problem || !r.id} aria-label={t("perms.approved.revoke_one", { what: words(r) })} onClick={() => void revoke(r)} className={button}>
              {t("perms.approved.revoke")}
            </button>
          </li>
        ))}
      </ul>
      {agents.length > 0 && (
        <ul className="space-y-1.5">
          {agents.map((a) => (
            <AcpRow key={a.agent} agent={a} root={root} above={approved.length > 0} disabled={busy} onRevoke={() => void drop(a)} />
          ))}
        </ul>
      )}
      {approved.length > 0 && <Exact rules={exact(approved)} />}
      {problem && <ProblemLine problem={problem} />}
      {revoked && !just && <p role="status">{t("perms.approved.revoked")}</p>}
      {undenied.length > 0 && (
        <div role={just ? "status" : undefined} className="space-y-0.5">
          <p className="font-medium">{t("perms.undenied.title")}</p>
          <p className="text-muted-fg">{t("perms.undenied.why")}</p>
          <ul className="space-y-0.5">
            {[...(just ? [just] : []), ...older].map((u) => (
              <Held key={u.id} held={u} what={inWords(u)} />
            ))}
          </ul>
        </div>
      )}
      {error && (
        <p role="alert" className="break-words text-red-300">
          {t("perms.found.failed", { error })}
        </p>
      )}
    </section>
  );
}

/** The agents not approved yet, each with its own button: for the settings, where there is no card. */
export function PendingAcp({ root, base, perms }: { root: string; base: string; perms: Perms }) {
  const t = useT();
  const { busy, error, act } = useChange(base);
  const [changed, setChanged] = useState<Set<string>>(new Set());
  const agents = perms.acp.filter((a) => !a.approved);
  if (!agents.length) return null;
  const row = (a: AcpAgent) => <AcpRow key={a.agent} agent={a} root={root} changed={changed.has(a.agent)} disabled={busy} onApprove={() => void approve(a)} />;
  const approve = (a: AcpAgent) =>
    act(async () => {
      setChanged(new Set());
      if (!(await approveAcp(root, a))) setChanged(new Set([a.agent]));
    });
  return (
    <section aria-label={t("perms.acp.title")} className="min-w-0 space-y-1.5 rounded border border-red-500/40 px-2 py-2 [overflow-wrap:anywhere]">
      <ul className="space-y-1.5">{agents.filter((a) => !a.problem).map(row)}</ul>
      <StuckAcp agents={agents.filter((a) => a.problem)} row={row} />
      {error && (
        <p role="alert" className="break-words text-red-300">
          {t("perms.found.failed", { error })}
        </p>
      )}
    </section>
  );
}
