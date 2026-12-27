import { useRef, useState } from "react";
import { grant, putPermissions, readPermissions, removeRules, type Approved as Granted, type Item, type Perms, type Unapproved as Found } from "../../claudePerms";
import { errorText } from "../../coded";
import { fmt, hasKey, useT, type MessageKey } from "../../i18n";
import { informs, textOf } from "./answered";
import { button, Cut, Exact, ProblemLine, RiskBadge, useWords } from "./parts";

// What the project's own files ask for. Unapproved: not used until the person
// approves it, one by one, or all at once what is a rule and not risky; what
// orch cannot stop is only said. Approved: what was approved, to revoke.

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
  return { busy, error, act, show };
}

type Props = { root: string; base: string; perms: Perms; onRead?: (perms: Perms) => void };

export function Unapproved({ root, base, perms, onRead, onApproved }: Props & { onApproved?: (ids: string[]) => void }) {
  const t = useT();
  const words = useWords();
  const { busy, error, act, show } = useChange(base, onRead);
  const [stale, setStale] = useState(false);
  const { problem } = perms;
  const asked = perms.unapproved.filter((r) => !informs(r));
  const read = perms.unapproved.filter(informs);
  const easy = asked.filter((r) => r.approvable && r.kind === "rule" && r.risk !== "risky");

  // What is granted is what was shown: a list that changed is shown first.
  const approve = (chosen: Found[]) =>
    act(async () => {
      setStale(false);
      const fresh = await readPermissions(base);
      const now = fresh?.unapproved.filter((r) => r.approvable) ?? [];
      if (fresh && !chosen.every((c) => now.some((r) => r.id === c.id && textOf(r) === textOf(c) && r.risk === c.risk))) {
        show(fresh);
        setStale(true);
        return;
      }
      await grant(root, chosen);
      onApproved?.(chosen.map((r) => r.id));
    });
  const refuse = (item: Found) =>
    act(async () => {
      await removeRules(root, [item.id]);
    });

  const off = busy || !!problem;
  return (
    <>
      {asked.length > 0 && (
        <section aria-labelledby="perms-found-title" className="min-w-0 space-y-1.5 rounded border border-line-strong px-2 py-2 [overflow-wrap:anywhere]">
          <h4 id="perms-found-title" className="font-medium">
            {t("perms.found.title", { count: asked.length })}
          </h4>
          <p className="text-muted-fg">{t("perms.found.body")}</p>
          <ul className="max-h-[30vh] space-y-1.5 overflow-auto">
            {asked.map((r) => (
              <li key={r.id} className="flex flex-wrap items-center gap-x-2 gap-y-1">
                <span className="min-w-0 flex-1 basis-24">
                  <span className="mr-1.5">
                    <Cut text={words(r)} />
                  </span>
                  {r.risk === "risky" && <RiskBadge risk={r.risk} />}
                  {!r.approvable && <span className="block text-amber-300">{t(reasonKey(r.reason))}</span>}
                  {r.unblockable && <span className="block text-amber-300">{t("perms.found.unblockable")}</span>}
                </span>
                {r.approvable && (
                  <button type="button" disabled={off} aria-label={t("perms.found.approve_one", { what: words(r) })} onClick={() => void approve([r])} className={button}>
                    {t("perms.found.approve")}
                  </button>
                )}
                <button type="button" disabled={off} aria-label={t("perms.found.remove_one", { what: words(r) })} onClick={() => void refuse(r)} className={button}>
                  {t("perms.found.remove")}
                </button>
              </li>
            ))}
          </ul>
          <Exact rules={exact(asked)} />
          {problem && <ProblemLine problem={problem} />}
          {stale && <p role="status">{t("perms.changed")}</p>}
          {error && (
            <p role="alert" className="break-words text-red-300">
              {t("perms.found.failed", { error })}
            </p>
          )}
          {easy.length > 1 && (
            <div className="flex flex-wrap items-center justify-end gap-2">
              {easy.length < asked.filter((r) => r.approvable).length && <span className="text-muted-fg">{t("perms.found.one_by_one")}</span>}
              <button type="button" disabled={off} onClick={() => void approve(easy)} className={button}>
                {t("perms.found.approve_all")}
              </button>
            </div>
          )}
        </section>
      )}
      {read.length > 0 && (
        <section aria-labelledby="perms-read-title" className="min-w-0 space-y-1 rounded border border-line px-2 py-2 [overflow-wrap:anywhere]">
          <h4 id="perms-read-title" className="font-medium">
            {t("perms.read.title")}
          </h4>
          <p className="text-muted-fg">{t("perms.reason.claude_reads_it")}</p>
          <ul className="max-h-[20vh] space-y-0.5 overflow-auto">
            {read.map((r) => (
              <li key={r.id}>
                <Cut text={words(r)} />
              </li>
            ))}
          </ul>
        </section>
      )}
    </>
  );
}

const reasonKey = (reason = ""): MessageKey => {
  const key = `perms.reason.${reason}`;
  return hasKey(key) ? (key as MessageKey) : "perms.reason.other";
};

export function Approved({ root, base, perms, onRead }: Props) {
  const t = useT();
  const words = useWords();
  const { busy, error, act } = useChange(base, onRead);
  const [revoked, setRevoked] = useState(false);
  const { approved, problem } = perms;
  if (!approved.length && !revoked) return null;
  const revoke = (item: Granted) =>
    act(async () => {
      setRevoked(false);
      await removeRules(root, [item.id]);
      setRevoked(true);
    });
  const from = (via: string) => (via === "desktop" ? t("perms.approved.via.desktop") : via === "cli" ? t("perms.approved.via.cli") : via);
  return (
    <section aria-labelledby="perms-approved-title" className="min-w-0 space-y-1.5 rounded border border-line-strong px-2 py-2 [overflow-wrap:anywhere]">
      <h4 id="perms-approved-title" className="font-medium">
        {t("perms.approved.title")}
      </h4>
      {approved.length > 0 && <p className="text-muted-fg">{t("perms.approved.body")}</p>}
      <ul className="max-h-[40vh] space-y-1.5 overflow-auto">
        {approved.map((r) => (
          <li key={r.id} className="flex flex-wrap items-center gap-x-2 gap-y-1">
            <span className="min-w-0 flex-1 basis-24">
              <span className="block">
                <Cut text={words(r)} />
              </span>
              <span className="block text-muted-fg">
                <Cut text={[r.at && fmt.dateTime(r.at), from(r.via)].filter(Boolean).join(" · ")} />
              </span>
            </span>
            <button type="button" disabled={busy || !!problem} aria-label={t("perms.approved.revoke_one", { what: words(r) })} onClick={() => void revoke(r)} className={button}>
              {t("perms.approved.revoke")}
            </button>
          </li>
        ))}
      </ul>
      {approved.length > 0 && <Exact rules={exact(approved)} />}
      {problem && <ProblemLine problem={problem} />}
      {revoked && <p role="status">{t("perms.approved.revoked")}</p>}
      {error && (
        <p role="alert" className="break-words text-red-300">
          {t("perms.found.failed", { error })}
        </p>
      )}
    </section>
  );
}
