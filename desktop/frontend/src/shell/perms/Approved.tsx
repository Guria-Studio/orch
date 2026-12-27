import { useRef, useState } from "react";
import { isOwn, putPermissions, readPermissions, removeRules, type Approved as Granted, type Item, type Perms } from "../../claudePerms";
import { errorText } from "../../coded";
import { fmt, useT } from "../../i18n";
import { textOf } from "./answered";
import { button, Cut, Exact, ProblemLine, useWords } from "./parts";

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

type Props = { root: string; base: string; perms: Perms; onRead?: (perms: Perms) => void };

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
      <ul className="space-y-1.5">
        {approved.map((r, i) => (
          <li key={`${i} ${r.id}`} className="flex flex-wrap items-center gap-x-2 gap-y-1">
            <span className="min-w-0 flex-1 basis-24">
              <span className="block">
                <Cut text={words(r)} />
              </span>
              {isOwn(r) ? (
                <>
                  <span className="block text-muted-fg">{t("perms.own.label")}</span>
                  <span className="block text-amber-300">{t("perms.own.warning")}</span>
                </>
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
