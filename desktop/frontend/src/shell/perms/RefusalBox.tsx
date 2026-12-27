import { useEffect, useRef, useState, type KeyboardEvent } from "react";
import { visible } from "../../agentTrust";
import { afterRetry, grant, putPermissions, readPermissions, reloadPermissions, retryAllowed, rulesKey, type Group, type Notice, type Problem, type RetryReply, type Rule } from "../../claudePerms";
import { errorText } from "../../coded";
import { useT } from "../../i18n";
import { Actions, button, Exact, GroupNotes, Groups, groupRules, primary, ProblemLine, useAction } from "./parts";

// One notice per refused task: what its agent was refused, in plain words, and
// "Allow and try again". One click when nothing in it is risky, else the
// grouped choice first. The click grants (Files.AllowClaude) and, only once
// that succeeded, queues the task again; when the second part fails, "Try
// again" does that part alone.
export function RefusalBox({
  project,
  root,
  notice,
  problem,
  groups,
  guard,
  onQueued,
}: {
  project: string; // projectBase
  root: string;
  notice: Notice;
  problem?: Problem;
  groups: readonly Group[]; // orch's, for what it says about them
  guard: () => boolean;
  onQueued?: (rules: Rule[], reply: RetryReply) => void;
}) {
  const t = useT();
  const action = useAction();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [stale, setStale] = useState(false);
  const [done, setDone] = useState<{ rules: Rule[]; reply: RetryReply } | null>(null);
  const [choosing, setChoosing] = useState(false);
  const running = useRef(false); // a double click lands before the button is off

  const { rules } = notice;
  const risky = rules.some((r) => r.risk === "risky" && !r.granted);
  const granted = rules.every((r) => r.granted);

  const run = async (chosen: Rule[]) => {
    if (running.current || !guard()) return;
    running.current = true;
    setBusy(true);
    setError("");
    setStale(false);
    try {
      // What is granted is what was shown: a list that changed is shown first.
      const fresh = await readPermissions(project);
      const now = fresh?.tasks.find((n) => n.task_id === notice.task_id);
      if (fresh && (!now || rulesKey(now.rules) !== rulesKey(rules))) {
        putPermissions(project, fresh);
        setStale(true);
        return;
      }
      // Which of them are granted by now is the fresh read's word.
      const current = chosen.map((r) => now?.rules.find((x) => x.rule === r.rule) ?? r);
      try {
        await grant(root, current);
      } catch (err) {
        setError(t("perms.failed", { error: errorText(err) }));
        return;
      }
      await reloadPermissions(project);
      try {
        const reply = await retryAllowed(project, notice.task_id, chosen);
        setDone({ rules: chosen, reply });
        onQueued?.(chosen, reply);
      } catch (err) {
        // The rules no longer cover what was refused: show what does, for the person to decide again.
        if ((err as { status?: number }).status === 409) {
          await reloadPermissions(project);
          setStale(true);
          return;
        }
        setError(t("perms.notqueued", { error: errorText(err) }));
      }
    } finally {
      running.current = false;
      setBusy(false);
      setChoosing(false);
    }
  };

  if (done) {
    const { next } = afterRetry(done.reply);
    return (
      <div role="status" className="min-w-0 space-y-0.5 [overflow-wrap:anywhere]">
        <p className="text-sky-300">{t("perms.notice.allowed", { what: done.rules.map(action).join(", ") })}</p>
        <p className="text-muted-fg">{t(next.msg, next.ids ? { ids: next.ids } : undefined)}</p>
      </div>
    );
  }

  const off = busy || (!!problem && !granted);
  return (
    <div className="min-w-0 space-y-1.5 rounded-md border border-amber-500/30 bg-amber-500/10 p-2 [overflow-wrap:anywhere]">
      <p className="font-medium text-amber-300">{t("perms.notice.title")}</p>
      {!notice.grantable ? (
        <>
          <ul className="space-y-0.5 font-mono text-2xs select-text">
            {notice.calls.map((c, i) => (
              <li key={i} className="break-all">
                {visible(c)}
              </li>
            ))}
          </ul>
          <p className="text-muted-fg">{t("perms.notice.not_grantable", { backend: visible(notice.backend) })}</p>
        </>
      ) : (
        <>
          {rules.length > 0 && (
            <>
              <Actions rules={rules} badges />
              <GroupNotes rules={rules} groups={groups} />
              <Exact rules={rules} />
            </>
          )}
          {notice.unfixable.length > 0 && (
            <div>
              <p className="text-muted-fg">{t("perms.notice.unfixable")}</p>
              <ul className="font-mono text-2xs select-text">
                {notice.unfixable.map((c, i) => (
                  <li key={i} className="break-all">
                    {visible(c)}
                  </li>
                ))}
              </ul>
            </div>
          )}
          {problem && !granted && <ProblemLine problem={problem} />}
          {stale && <p role="status">{t("perms.changed")}</p>}
          {error && (
            <p role="alert" className="break-words text-red-300">
              {error}
            </p>
          )}
          {rules.length > 0 && (
            <button type="button" disabled={off} onClick={() => (risky ? setChoosing(true) : void run(rules))} className={primary}>
              {busy ? t("perms.working") : t(granted ? "perms.notice.retry" : risky ? "perms.notice.choose" : "perms.notice.allow")}
            </button>
          )}
        </>
      )}
      {choosing && <Choice task={notice.task_id} rules={rules} sent={groups} busy={busy} onAllow={(chosen) => void run(chosen)} onClose={() => !busy && setChoosing(false)} />}
    </div>
  );
}

// The grouped choice for a task with something risky. Cancel has the focus, so
// Enter allows nothing; Escape and a click outside are Cancel.
function Choice({ task, rules, sent, busy, onAllow, onClose }: { task: string; rules: Rule[]; sent: readonly Group[]; busy: boolean; onAllow: (chosen: Rule[]) => void; onClose: () => void }) {
  const t = useT();
  const groups = groupRules(rules, sent);
  const [flipped, setFlipped] = useState<Set<string>>(new Set());
  const checked = (g: { id: string; checked: boolean }) => g.checked !== flipped.has(g.id);
  const cancel = useRef<HTMLButtonElement>(null);
  useEffect(() => cancel.current?.focus(), []);
  const chosen = groups.filter(checked).flatMap((g) => g.rules);
  const onKeyDown = (e: KeyboardEvent) => {
    if (e.key === "Escape") {
      e.preventDefault();
      onClose();
    }
  };
  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/60 backdrop-blur-[2px]" onMouseDown={(e) => e.target === e.currentTarget && onClose()}>
      <div role="dialog" aria-modal="true" aria-labelledby="perms-choose-title" onKeyDown={onKeyDown} className="flex max-h-[88vh] w-[560px] max-w-[94vw] flex-col gap-3 rounded-xl border border-line-strong bg-card p-4 text-left text-xs text-fg shadow-2xl">
        <h2 id="perms-choose-title" className="text-sm font-semibold">
          {t("perms.choose.title", { task })}
        </h2>
        <div className="min-h-0 overflow-auto">
          <Groups
            groups={groups}
            checked={checked}
            disabled={busy}
            onToggle={(g) =>
              setFlipped((s) => {
                const next = new Set(s);
                if (!next.delete(g.id)) next.add(g.id);
                return next;
              })
            }
          />
        </div>
        <div className="flex justify-end gap-2">
          <button ref={cancel} type="button" disabled={busy} onClick={onClose} className={button}>
            {t("perms.choose.cancel")}
          </button>
          <button type="button" disabled={busy || chosen.length === 0} onClick={() => onAllow(chosen)} className={primary}>
            {busy ? t("perms.working") : t("perms.notice.allow")}
          </button>
        </div>
      </div>
    </div>
  );
}
