import { useRef, useState } from "react";
import { visible } from "../../agentTrust";
import { markBehind, useBehind, afterRetry, grant, putPermissions, readPermissions, reloadPermissions, retryAllowed, rulesKey, type Group, type Notice, type Problem, type RetryReply, type Rule } from "../../claudePerms";
import { causeOf, errorText } from "../../coded";
import { fmt, useT } from "../../i18n";
import { button, Exact, GroupNotes, primary, ProblemLine, RiskBadge, useAction, useNames, useNote } from "./parts";
import { RowList } from "./RowList";
import { ident } from "./answered";
import { useModal } from "./modal";
import { commandsOf, level, ruleRow, type Row, isHeld, noteOf } from "./rows";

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
  const say = useNote();
  const named = useNames(notice.rules.map((r) => ({ ...r, kind: "rule" as const })));
  const name = (r: Rule) => named({ ...r, kind: "rule" });
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [stale, setStale] = useState(false);
  const [done, setDone] = useState<{ rules: Rule[]; reply: RetryReply } | null>(null);
  const [choosing, setChoosing] = useState(false);
  const running = useRef(false); // a double click lands before the button is off

  const { rules } = notice;
  const behind = useBehind(project) || problem?.code === "claude.server_unsupported";
  // What is risky, or no dialog ticks, is reviewed first.
  const review = rules.some((r) => (level(r.risk) === 2 || isHeld(r)) && !r.granted);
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
        if (causeOf(err)?.code === "claude.server_unsupported") markBehind(project);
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
        <p className="text-sky-300">{t("perms.notice.allowed", { what: done.rules.map(name).join(", ") })}</p>
        <p className="text-muted-fg">{t(next.msg, next.ids ? { ids: next.ids } : undefined)}</p>
      </div>
    );
  }

  // The program a command rule names; anything else in its plain words.
  const program = (r: Rule) => /^Bash\(([^ :)]+)/.exec(r.rule)?.[1] ?? action(r);
  // On the board the line may be cut: what is risky is said first.
  const said = compact ? [...rules].sort((a, b) => level(b.risk) - level(a.risk)) : rules;
  const what = said.length ? [...new Set(said.map((r) => visible(program(r))))] : notice.calls.map((c) => visible(c));
  // A program orch does not know is explained by itself, not by its whole group.
  const unknown = (r: Rule) => (r.group === "other" ? /^Bash\(([^ :)]+)/.exec(r.rule)?.[1] : undefined);
  // With settings that cannot be written, no button could work: the line says what to do.
  const offered = notice.grantable && rules.length > 0 && !(problem && !granted) && !behind;
  const label = t(granted ? "perms.notice.retry" : review ? "perms.notice.choose" : "perms.notice.allow");
  // The board's card is narrow: a word shows, the whole label is its name.
  const short = compact && !granted && !busy;
  const act = offered && (
    <button type="button" aria-label={short ? label : undefined} disabled={busy} onClick={() => (review ? setChoosing(true) : void run(rules))} className={primary}>
      {busy ? t("perms.working") : short ? t(review ? "perms.notice.choose_short" : "perms.notice.allow_short") : label}
    </button>
  );
  const trouble = (
    <>
      {problem && !granted && notice.grantable && <ProblemLine problem={problem} />}
      {behind && !error && !problem && <ProblemLine problem={{ code: "claude.server_unsupported", reason: "" }} />}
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
                {rules.map((r, i) => (
                  <li key={`${i} ${r.id}`} className="break-words">
                    <span className="mr-1.5">{name(r)}</span>
                    {level(r.risk) === 2 && <RiskBadge risk={r.risk} />}
                    {unknown(r) && <span className="block text-muted-fg">{t("perms.explain.other", { program: visible(unknown(r)!) })}</span>}
                    {r.at && <span className="block text-muted-fg">{t("perms.revoked.on", { date: fmt.dateTime(r.at) })}</span>}
                    {noteOf(r) && <span className="block text-muted-fg">{say(noteOf(r)!)}</span>}
                    {r.secrets && r.examples?.[0] && <span className="block font-mono text-2xs break-all select-text">{visible(r.examples[0])}</span>}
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

// A refusal to review: the refused commands, a checkbox per rule (the risky
// ones and those no dialog ticks unticked) and one button. Cancel has the focus, so Enter
// allows nothing; Escape and a click outside are Cancel.
function Choice({ task, rules, calls, busy, onAllow, onClose }: { task: string; rules: Rule[]; calls: string[]; busy: boolean; onAllow: (chosen: Rule[]) => void; onClose: () => void }) {
  const t = useT();
  const [flipped, setFlipped] = useState<Set<string>>(new Set());
  const held = new Set(rules.filter((r) => isHeld(r) && !r.granted).map((r) => r.rule));
  const ticked = (r: Row) => (r.level < 2 && !held.has(r.item.rule ?? "")) !== flipped.has(r.key);
  const { box, first } = useModal(onClose);
  const rows = rules.map((r, i) => ({ ...ruleRow(r), key: `${i} ${ident(r)}` }));
  const chosen = rules.filter((_, i) => ticked(rows[i]));
  const under = (r: Row) => commandsOf(r.item.rule ?? "", r.examples, calls);
  const rest = calls.filter((c) => !rows.some((r) => under(r).includes(c)));
  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/60 p-3" onMouseDown={(e) => e.target === e.currentTarget && onClose()}>
      <div ref={box} role="dialog" aria-modal="true" aria-labelledby="perms-choose-title" className="flex max-h-[min(90vh,100%)] w-[560px] max-w-full flex-col gap-3 rounded-xl border border-line-strong bg-card p-4 text-left text-xs text-fg shadow-2xl">
        <h2 id="perms-choose-title" className="shrink-0 text-sm font-semibold">
          {t("perms.choose.title", { task })}
        </h2>
        <div tabIndex={0} className="min-h-0 flex-1 space-y-2 overflow-auto">
          {rest.length > 0 && (
            <ul className="space-y-0.5 rounded-md border border-line bg-bg p-1.5 font-mono text-2xs select-text">
              {rest.map((c, i) => (
                <li key={i} className="break-all">
                  {visible(c)}
                </li>
              ))}
            </ul>
          )}
          <RowList
            rows={rows}
            commands={under}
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
            <button ref={first} type="button" disabled={busy} onClick={onClose} className={`mr-auto ${button}`}>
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
