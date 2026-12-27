import { useEffect, useRef, useState, type KeyboardEvent } from "react";
import { visible } from "../../agentTrust";
import { afterRetry, grant, putPermissions, readPermissions, reloadPermissions, retryAllowed, rulesKey, type Group, type Notice, type Problem, type RetryReply, type Rule } from "../../claudePerms";
import { errorText } from "../../coded";
import { useT } from "../../i18n";
import { button, Exact, GroupNotes, primary, ProblemLine, RiskBadge, useAction } from "./parts";
import { RowList } from "./RowList";
import { level, ruleRow, type Row } from "./rows";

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
  compact,
}: {
  project: string; // projectBase
  root: string;
  notice: Notice;
  problem?: Problem;
  groups: readonly Group[]; // orch's, for what it says about them
  guard: () => boolean;
  onQueued?: (rules: Rule[], reply: RetryReply) => void;
  compact?: boolean; // the board's card: what was refused and the button; the page explains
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
  const risky = rules.some((r) => level(r.risk) === 2 && !r.granted);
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

  // The program a command rule names; anything else in its plain words.
  const short = (r: Rule) => /^Bash\(([^ :)]+)/.exec(r.rule)?.[1] ?? action(r);
  const what = rules.length ? [...new Set(rules.map((r) => visible(short(r))))] : notice.calls.map((c) => visible(c));
  // A program orch does not know is explained by itself, not by its whole group.
  const unknown = (r: Rule) => (r.group === "other" ? /^Bash\(([^ :)]+)/.exec(r.rule)?.[1] : undefined);
  // With settings that cannot be written, no button could work: the line says what to do.
  const offered = notice.grantable && rules.length > 0 && !(problem && !granted);
  const act = offered && (
    <button type="button" disabled={busy} onClick={() => (risky ? setChoosing(true) : void run(rules))} className={primary}>
      {busy ? t("perms.working") : t(granted ? "perms.notice.retry" : risky ? "perms.notice.choose" : "perms.notice.allow")}
    </button>
  );
  const trouble = (
    <>
      {problem && !granted && notice.grantable && <ProblemLine problem={problem} />}
      {stale && <p role="status">{t("perms.changed")}</p>}
      {error && (
        <p role="alert" className="break-words text-red-300">
          {error}
        </p>
      )}
    </>
  );
  const choice = choosing && <Choice task={notice.task_id} rules={rules} calls={notice.calls} busy={busy} onAllow={(chosen) => void run(chosen)} onClose={() => !busy && setChoosing(false)} />;
  if (compact) {
    return (
      <div className="min-w-0 space-y-1.5 rounded-md border border-amber-500/30 bg-amber-500/10 p-2 [overflow-wrap:anywhere]">
        <p className="line-clamp-2 text-amber-300 [overflow-wrap:anywhere]">{t("perms.notice.refused", { what: what.join(", ") })}</p>
        {trouble}
        {act}
        {choice}
      </div>
    );
  }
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
              <ul className="space-y-0.5">
                {rules.map((r) => (
                  <li key={r.rule} className="break-words">
                    <span className="mr-1.5">{action(r)}</span>
                    {level(r.risk) === 2 && <RiskBadge risk={r.risk} />}
                    {unknown(r) && <span className="block text-muted-fg">{t("perms.explain.other", { program: visible(unknown(r)!) })}</span>}
                    {r.blocked_by && <span className="block text-amber-300">{t("perms.blocked_by", { rule: visible(r.blocked_by) })}</span>}
                  </li>
                ))}
              </ul>
              <GroupNotes rules={rules.filter((r) => !unknown(r))} groups={groups} />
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
          {trouble}
          {act}
        </>
      )}
      {choice}
    </div>
  );
}

// A risky refusal is reviewed once: the refused commands, a checkbox per rule
// (the risky ones unticked) and one button. Cancel has the focus, so Enter
// allows nothing; Escape and a click outside are Cancel.
function Choice({ task, rules, calls, busy, onAllow, onClose }: { task: string; rules: Rule[]; calls: string[]; busy: boolean; onAllow: (chosen: Rule[]) => void; onClose: () => void }) {
  const t = useT();
  const [flipped, setFlipped] = useState<Set<string>>(new Set());
  const ticked = (r: Row) => r.level < 2 !== flipped.has(r.key);
  const cancel = useRef<HTMLButtonElement>(null);
  useEffect(() => cancel.current?.focus({ preventScroll: true }), []);
  const rows = rules.map(ruleRow);
  const chosen = rules.filter((r) => ticked(ruleRow(r)));
  const onKeyDown = (e: KeyboardEvent) => {
    if (e.key === "Escape") {
      e.preventDefault();
      onClose();
    }
  };
  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/60 p-3" onMouseDown={(e) => e.target === e.currentTarget && onClose()}>
      <div role="dialog" aria-modal="true" aria-labelledby="perms-choose-title" onKeyDown={onKeyDown} className="flex max-h-[min(90vh,100%)] w-[560px] max-w-full flex-col gap-3 rounded-xl border border-line-strong bg-card p-4 text-left text-xs text-fg shadow-2xl">
        <h2 id="perms-choose-title" className="shrink-0 text-sm font-semibold">
          {t("perms.choose.title", { task })}
        </h2>
        <div tabIndex={0} className="min-h-0 flex-1 space-y-2 overflow-auto">
          <ul className="space-y-0.5 rounded-md border border-line bg-bg p-1.5 font-mono text-2xs select-text">
            {calls.map((c, i) => (
              <li key={i} className="break-all">
                {visible(c)}
              </li>
            ))}
          </ul>
          <RowList
            rows={rows}
            ticked={ticked}
            disabled={busy}
            onToggle={(r) =>
              setFlipped((s) => {
                const next = new Set(s);
                if (!next.delete(r.key)) next.add(r.key);
                return next;
              })
            }
          />
        </div>
        <footer className="shrink-0 space-y-2">
          <p className="text-muted-fg">{t("perms.choose.left")}</p>
          <div className="flex flex-wrap items-center justify-end gap-2">
            <button ref={cancel} type="button" disabled={busy} onClick={onClose} className={`mr-auto ${button}`}>
              {t("perms.choose.cancel")}
            </button>
            <button type="button" disabled={busy || chosen.length === 0} onClick={() => onAllow(chosen)} className={primary}>
              {busy ? t("perms.working") : t("perms.choose.allow", { count: chosen.length })}
            </button>
          </div>
        </footer>
      </div>
    </div>
  );
}
