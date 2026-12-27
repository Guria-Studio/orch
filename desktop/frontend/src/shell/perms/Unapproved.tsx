import { useRef, useState } from "react";
import { grant, putPermissions, readPermissions, removeRules, type Perms, type Unapproved as Found } from "../../claudePerms";
import { errorText } from "../../coded";
import { useT } from "../../i18n";
import { button, Exact, ProblemLine, RiskBadge, useAction } from "./parts";

// Allow rules found in the project's settings that nobody on this machine
// approved: not used until the person approves them, one by one or, when none
// is risky, all at once. They never hold a run back.
export function Unapproved({ root, base, perms, onRead }: { root: string; base: string; perms: Perms; onRead?: (perms: Perms) => void }) {
  const t = useT();
  const action = useAction();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [stale, setStale] = useState(false);
  const running = useRef(false);
  const { unapproved, problem } = perms;
  if (!unapproved.length) return null;
  const approvable = unapproved.filter((r) => r.approvable);
  const all = approvable.length > 1 && !unapproved.some((r) => r.risk === "risky");

  const read = async () => {
    const fresh = await readPermissions(base);
    if (!fresh) return null; // what was shown stays
    putPermissions(base, fresh);
    onRead?.(fresh);
    return fresh;
  };

  const act = async (work: () => Promise<void>) => {
    if (running.current) return;
    running.current = true;
    setBusy(true);
    setError("");
    setStale(false);
    try {
      await work();
    } catch (err) {
      setError(errorText(err));
    } finally {
      running.current = false;
      setBusy(false);
    }
  };

  // What is granted is what was shown: a list that changed is shown first.
  const approve = (chosen: Found[]) =>
    act(async () => {
      const fresh = await readPermissions(base);
      const now = fresh?.unapproved.filter((r) => r.approvable) ?? [];
      const there = chosen.every((c) => now.some((r) => r.rule === c.rule && r.risk === c.risk));
      if (fresh && !there) {
        putPermissions(base, fresh);
        onRead?.(fresh);
        setStale(true);
        return;
      }
      await grant(root, chosen);
      await read();
    });
  const remove = (rule: Found) =>
    act(async () => {
      await removeRules(root, [rule.rule]);
      await read();
    });

  const off = busy || !!problem;
  return (
    <section aria-labelledby="perms-found-title" className="space-y-1.5 rounded border border-line-strong px-3 py-2">
      <h4 id="perms-found-title" className="font-medium">
        {t("perms.found.title")}
      </h4>
      <p className="text-muted-fg">{t("perms.found.body")}</p>
      <ul className="max-h-[30vh] space-y-1 overflow-auto">
        {unapproved.map((r) => (
          <li key={r.rule} className="flex flex-wrap items-center gap-2">
            <span className="min-w-0 flex-1 break-words">
              <span className="mr-1.5">{action(r)}</span>
              {r.risk === "risky" && <RiskBadge risk={r.risk} />}
            </span>
            {r.approvable && (
              <button type="button" disabled={off} aria-label={t("perms.found.approve_one", { what: action(r) })} onClick={() => void approve([r])} className={button}>
                {t("perms.found.approve")}
              </button>
            )}
            <button type="button" disabled={off} aria-label={t("perms.found.remove_one", { what: action(r) })} onClick={() => void remove(r)} className={button}>
              {t("perms.found.remove")}
            </button>
          </li>
        ))}
      </ul>
      <Exact rules={unapproved} />
      {problem && <ProblemLine problem={problem} />}
      {stale && <p role="status">{t("perms.changed")}</p>}
      {error && (
        <p role="alert" className="break-words text-red-300">
          {t("perms.found.failed", { error })}
        </p>
      )}
      {all && (
        <div className="flex justify-end">
          <button type="button" disabled={off} onClick={() => void approve(approvable)} className={button}>
            {t("perms.found.approve_all")}
          </button>
        </div>
      )}
    </section>
  );
}
