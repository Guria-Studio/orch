import { useRef, useState } from "react";
import { visible } from "../../agentTrust";
import { approveAcp, grant, leave, leaveAcp, lostOwn, readPermissions, reloadPermissions, type AcpAgent, type Item, type Perms, type Rule } from "../../claudePerms";
import { causeOf, errorText } from "../../coded";
import { parseRoot } from "../../hosts";
import { useT, type MessageKey } from "../../i18n";
import { ident, informs, recordAnswered, textOf, unanswered, unknownKey, type Answered } from "./answered";
import { AcpRow, StuckAcp } from "./Acp";
import { Approved, OwnNotice } from "./Approved";
import { useModal } from "./modal";
import { button, Cut, Exact, primary, ProblemLine, useList, useNames } from "./parts";
import { RowList } from "./RowList";
import { rowsOf, type Row } from "./rows";

// The card before a run, also opened from the run panel's quiet line: one list
// of checkboxes and one button that says what it does. What is not ticked when
// a run starts is recorded as left out, which forbids it; a run whose answer
// cannot be saved does not start.

export const WAIT_MS = 1500;

// What a card draws: all of what is missing but what was answered when it opened (seen).
export type Open = { perms: Perms; seen: Answered | null; run: boolean };
export const shownBy = (perms: Perms, seen: Answered | null) => (seen ? unanswered(perms, seen) : perms);

const key = (p: Perms, all: Perms) => JSON.stringify([rowsOf(p, all).map((r) => [r.key, r.item.risk, r.approvable]), p.unapproved.filter(informs).map(ident), p.acp.map((a) => [a.agent, a.pin, a.approved, a.left ?? false, a.may_run_project_files ?? false, a.problem ?? "", a.problem_code ?? ""])]);

type Props = {
  root: string;
  base: string;
  open: Open;
  tasks?: number; // that the run would take
  back?: () => HTMLElement | null;
  onChange: (p: Perms) => void;
  onAnswer: (go: boolean) => void;
};

export function RunCard({ root, base, open, tasks, back, onChange, onAnswer }: Props) {
  const t = useT();
  const list = useList();
  const { seen, run } = open;
  const perms = shownBy(open.perms, seen);
  const [flipped, setFlipped] = useState<Set<string>>(new Set());
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [old, setOld] = useState(false); // the server's part cannot record
  const [stale, setStale] = useState(false);
  // What was pressed when the answer could not be saved, and what of it was.
  const [unsaved, setUnsaved] = useState<"allow" | "start" | null>(null);
  const [saved, setSaved] = useState<string[]>([]);
  const [changed, setChanged] = useState<Set<string>>(new Set()); // agents whose command moved
  const running = useRef(false);

  const { problem } = perms;
  const behind = old || problem?.code === "claude.server_unsupported";
  const blocked = behind || !!problem;
  const rows = rowsOf(perms, open.perms);
  const sections = [
    { id: "recommended" },
    { id: "decide", title: "perms.risk.decide", tone: "" },
    { id: "risky", title: "perms.run.apart", tone: "text-amber-300" },
  ].map((s, level) => ({ ...s, rows: rows.filter((r) => r.level === level) }));
  const read = perms.unapproved.filter((r) => informs(r) && !unknownKey(r));
  const unknown = perms.unapproved.filter(unknownKey);
  // Named over all the card shows, so that no two lines read the same.
  const words = useNames([...rows.map((r) => r.item), ...read, ...unknown, ...(run ? [] : open.perms.approved)]);
  const lost = run ? lostOwn(open.perms) : [];
  const give = (r: Rule) =>
    answering(async () => {
      await grant(root, [{ id: r.id }]);
      const fresh = await readPermissions(base, WAIT_MS);
      if (fresh) onChange(fresh);
      void reloadPermissions(base);
    });
  const values = (items: readonly Item[]) => <Exact rules={items.map((r) => ({ rule: textOf(r) }))} />;
  const ticked = (r: Row) => !blocked && r.approvable && (r.level === 0) !== flipped.has(r.key);
  const chosen = rows.filter(ticked);
  // Agents apart from the claude rules: their own ticks, never set beforehand.
  const local = parseRoot(root).host === "local";
  const agents = perms.acp.filter((a) => !a.approved);
  const [agreed, setAgreed] = useState<Set<string>>(new Set());
  // By agent: two with one command have one pin, and are two decisions.
  const mine = (a: AcpAgent) => JSON.stringify([a.agent, a.pin]);
  const approving = local ? agents.filter((a) => !a.problem && agreed.has(mine(a))) : [];
  const count = chosen.length + approving.length;
  const tickable = local ? agents.filter((a) => !a.problem) : [];
  const reviewed = agents.filter((a) => !a.problem);
  const stuck = agents.filter((a) => a.problem);
  // Whether its tasks wait: this Mac records the leave before the run; a server
  // holds them where the folder is already answered, or the run answers it.
  const answers = !behind && rows.some((r) => r.id);
  const held = (a: AcpAgent) => local || a.required || answers;
  const acpRow = (a: AcpAgent) => (
    <AcpRow key={a.agent} agent={a} root={root} run={run} held={held(a)} above={rows.length > 0} changed={changed.has(a.agent)} disabled={busy} checked={agreed.has(mine(a))} onToggle={() => agree(mine(a))} />
  );
  // A changed tick is another answer: what failed is not what to repeat.
  const answerChanged = () => {
    setUnsaved(null);
    setError("");
  };
  const agree = (key: string) => (
    answerChanged(),
    setAgreed((s) => {
      const next = new Set(s);
      if (!next.delete(key)) next.add(key);
      return next;
    })
  );
  const toggle = (r: Row) => (
    answerChanged(),
    setFlipped((s) => {
      const next = new Set(s);
      if (!next.delete(r.key)) next.add(r.key);
      return next;
    })
  );

  // An answer is remembered; Cancel is none. Before a run what was not ticked
  // is recorded first, and the run waits for it: unrecorded, it is not denied.
  // A server too old to record anything is said, and the person may still start.
  const done = async (approved: readonly Row[], allowed: readonly AcpAgent[] = []) => {
    if (run) {
      if (behind) return onAnswer(true);
      // Never an empty id, nor one that names what was approved.
      const kept = new Set(["", ...approved.map((r) => r.id), ...open.perms.approved.map((r) => r.id)]);
      const out = [...new Set(rows.map((r) => r.id).filter((id) => !kept.has(id)))];
      await leave(root, out);
      // An agent not ticked is recorded too, so that its tasks wait. A
      // server's cannot be recorded from here: its row says so.
      if (local) {
        if (out.length) setSaved((s) => [...new Set([...s, t("perms.run.saved_left")])]);
        const yes = new Set(allowed.map(mine));
        await leaveAcp(
          root,
          perms.acp.filter((a) => !a.approved && !a.left && !yes.has(mine(a))).map((a) => a.agent),
        );
      }
    }
    recordAnswered(root, perms);
    onAnswer(true);
  };
  // One answer at a time.
  const answering = async (work: () => Promise<void>, pressed: "allow" | "start" | null = null) => {
    if (running.current) return;
    running.current = true;
    setBusy(true);
    setError("");
    setStale(false);
    setUnsaved(null);
    try {
      await work();
    } catch (err) {
      const tooOld = causeOf(err)?.code === "claude.server_unsupported";
      if (tooOld) setOld(true);
      else if (run && pressed) setUnsaved(pressed);
      // A server too old to record a start has its own explanation, said below.
      if (!tooOld || pressed !== "start") setError(t(run && pressed && !tooOld ? "perms.run.not_saved" : "perms.failed", { error: errorText(err) }));
    } finally {
      running.current = false;
      setBusy(false);
    }
  };
  const allow = () =>
    answering(async () => {
      // What is granted is what was shown: a list that changed is shown first.
      const fresh = await readPermissions(base, WAIT_MS);
      if (fresh && key(shownBy(fresh, seen), fresh) !== key(perms, open.perms)) {
        onChange(fresh);
        const now = shownBy(fresh, seen);
        if (!rowsOf(now, fresh).length && !now.acp.some((a) => !a.approved)) return onAnswer(true);
        const moved = now.acp.filter((a) => perms.acp.some((b) => b.agent === a.agent && mine(b) !== mine(a))).map((a) => a.agent);
        setChanged(new Set(moved));
        // Said on the agent's row when that is all that moved.
        setStale(!moved.length || key({ ...now, acp: [] }, fresh) !== key({ ...perms, acp: [] }, open.perms));
        return;
      }
      // What got saved, to say it when the rest does not.
      const kept: string[] = [];
      try {
        await grant(
          root,
          chosen.map((r) => ({ id: r.id })),
        );
        kept.push(...chosen.map((r) => words(r.item)));
        for (const a of approving) {
          if (await approveAcp(root, a)) {
            kept.push(t("perms.acp.name", { agent: visible(a.agent) }));
            continue;
          }
          // Not what was shown: say so, and start nothing.
          const after = await readPermissions(base, WAIT_MS);
          if (after) onChange(after);
          setSaved((s) => [...new Set([...s, ...kept])]);
          setAgreed(new Set());
          setChanged((s) => new Set(s).add(a.agent));
          return;
        }
        void reloadPermissions(base);
        await done(chosen, approving);
      } catch (err) {
        // A grant can stop part way: what is approved now is read, not guessed.
        const after = await readPermissions(base, WAIT_MS);
        const approved = new Set(after?.approved.map((r) => r.id));
        kept.push(...chosen.filter((r) => approved.has(r.id)).map((r) => words(r.item)));
        if (kept.length) {
          if (after) onChange(after);
          setSaved((s) => [...new Set([...s, ...kept])]);
        }
        throw err;
      }
    }, "allow");
  const start = () => answering(() => done([]), "start");
  // Opened from the quiet line, there is no run to cancel: closing is enough.
  const close = () => (run ? onAnswer(false) : void done([]));
  // Focus starts on Cancel: Enter allows nothing.
  const { box, first } = useModal(() => !running.current && close(), back);
  // What there is to look over, by how it comes; a part with none is not said.
  const at = (n: 0 | 1 | 2) => rows.filter((r) => r.level === n).length;
  const parts = [
    at(0) ? t(blocked ? "perms.review.sure" : "perms.review.ticked", { count: at(0) }) : "",
    at(1) ? t("perms.review.decide", { count: at(1) }) : "",
    at(2) + reviewed.length ? t("perms.review.risky", { count: at(2) + reviewed.length }) : "",
  ].filter(Boolean);
  const need = reviewed.every(held) ? "" : "un";
  const stuckPart = stuck.length ? t("perms.run.stuck_part", { count: stuck.length }) : "";
  const apart =
    reviewed.length && stuck.length
      ? `${list([t(need ? "perms.run.unheld_part" : "perms.run.need_part", { count: reviewed.length }), stuckPart])}.`
      : reviewed.length
        ? t(need ? "perms.run.acp_unheld" : "perms.run.acp", { count: reviewed.length })
        : stuck.length
          ? t(stuck.every(held) ? "perms.run.stuck_all" : "perms.run.stuck_all_unheld")
          : "";
  const about = rows.length
    ? [t("perms.review.total", { count: rows.length + reviewed.length, parts: list(parts) }), stuckPart && `${stuckPart}.`, rows.some((r) => r.found) ? t("perms.review.found") : ""].filter(Boolean).join(" ")
    : apart || t(run ? "perms.run.body" : "perms.optional.body");
  // With only risky things and none ticked, starting without them is the answer.
  const onlyRisky = rows.length + tickable.length > 0 && rows.every((r) => r.level === 2);

  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/60 p-3">
      <div ref={box} role="dialog" aria-modal="true" aria-labelledby="perms-run-title" className="flex max-h-[min(90vh,100%)] w-[560px] max-w-full flex-col gap-3 rounded-xl border border-line-strong bg-card p-4 text-left text-xs text-fg shadow-2xl">
        <header className="shrink-0 space-y-1">
          <h2 id="perms-run-title" className="text-sm font-semibold">
            {t(run ? "perms.run.title" : "perms.optional.title")}
          </h2>
          {run && !!tasks && <p>{t("perms.run.tasks", { count: tasks })}</p>}
          <p className="text-muted-fg">{about}</p>
        </header>
        <div tabIndex={0} className="min-h-0 flex-1 space-y-3 overflow-auto">
          {lost.length > 0 && <OwnNotice lost={lost} busy={busy || blocked} onGive={(r) => void give(r)} />}
          {sections.map(({ id, title, tone, rows }) => {
            const apart = id === "risky" ? reviewed : [];
            if (!rows.length && !apart.length) return null;
            // "Tick only what you need" is for where there is something to tick.
            const heading = rows.length || (apart.length && tickable.length) ? title : undefined;
            const content = (
              <>
                {rows.length > 0 && <RowList denies={!behind} rows={rows} nameOf={(r) => words(r.item)} ticked={ticked} onToggle={toggle} disabled={busy || blocked} />}
                {apart.length > 0 && (
                  <ul aria-label={t("perms.acp.title")} className="space-y-1">
                    {apart.map(acpRow)}
                  </ul>
                )}
              </>
            );
            return heading ? (
              <section key={id} aria-labelledby={`perms-${id}-title`} className="space-y-1">
                <h3 id={`perms-${id}-title`} className={`font-medium ${tone}`}>
                  {t(heading as MessageKey)}
                </h3>
                {content}
              </section>
            ) : (
              <div key={id}>{content}</div>
            );
          })}
          <StuckAcp agents={stuck} row={acpRow} />
          {read.length > 0 && (
            <details>
              <summary className="cursor-pointer text-muted-fg hover:text-fg">{t("perms.read.summary", { count: read.length })}</summary>
              <ul className="mt-1 space-y-0.5 [overflow-wrap:anywhere]">
                {read.map((r, i) => (
                  <li key={i}>
                    <Cut text={words(r)} />
                  </li>
                ))}
              </ul>
              {values(read)}
            </details>
          )}
          {unknown.length > 0 && (
            <div className="space-y-0.5 text-muted-fg [overflow-wrap:anywhere]">
              <p>{t("perms.reason.unknown_key")}</p>
              <ul>
                {unknown.map((r, i) => (
                  <li key={i}>
                    <Cut text={words(r)} />
                  </li>
                ))}
              </ul>
              {values(unknown)}
            </div>
          )}
          {!run && <Approved root={root} base={base} perms={open.perms} onRead={onChange} named={words} />}
        </div>
        <footer className="shrink-0 space-y-2">
          {rows.length > 0 && <p className="text-muted-fg">{t(run && behind ? "perms.run.not_denied" : rows.some((r) => r.unblockable) ? "perms.run.left_except" : "perms.run.left")}</p>}
          {perms.settings_tracked && (rows.length > 0 || (!run && open.perms.approved.length > 0)) && <p className="text-muted-fg">{t("perms.tracked")}</p>}
          {problem ? <ProblemLine problem={problem} /> : behind && !error && <ProblemLine problem={{ code: "claude.server_unsupported", reason: "" }} />}
          {stale && <p role="status">{t("perms.changed")}</p>}
          {saved.length > 0 && <p>{t("perms.run.saved", { what: list(saved) })}</p>}
          {error && (
            <p role="alert" className="break-words text-red-300">
              {error}
            </p>
          )}
          <div className="flex flex-wrap items-center justify-end gap-2">
            <button ref={first} type="button" disabled={busy} onClick={close} className="mr-auto rounded px-1.5 py-1 text-muted-fg hover:text-fg disabled:opacity-50">
              {t(run ? "perms.run.cancel" : "perms.optional.close")}
            </button>
            {/* After a failed save there is one way on: the same press again. */}
            {unsaved ? (
              <button type="button" disabled={busy} onClick={() => void (unsaved === "allow" ? allow() : start())} className={primary}>
                {t("perms.run.retry")}
              </button>
            ) : (
              <>
                {run && count > 0 && (
                  <button type="button" disabled={busy} onClick={() => void start()} className={button}>
                    {t("perms.run.skip")}
                  </button>
                )}
                {count > 0 ? (
                  <button type="button" disabled={busy} onClick={() => void allow()} className={primary}>
                    {busy ? t("perms.working") : t(run ? "perms.run.go" : "perms.optional.allow", { count })}
                  </button>
                ) : (
                  run && (
                    <button type="button" disabled={busy} onClick={() => void start()} className={primary}>
                      {t(onlyRisky ? "perms.run.skip" : "perms.run.start")}
                    </button>
                  )
                )}
              </>
            )}
          </div>
        </footer>
      </div>
    </div>
  );
}
