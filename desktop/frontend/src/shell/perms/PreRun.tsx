import { useCallback, useEffect, useLayoutEffect, useRef, useState, type KeyboardEvent } from "react";
import { grant, leave, readPermissions, reloadPermissions, rulesKey, usePermissions, type Group, type Perms } from "../../claudePerms";
import { errorText } from "../../coded";
import { toastError } from "../../toasts";
import { t as tr, useT } from "../../i18n";
import { button, Groups, primary, ProblemLine } from "./parts";
import { informs, readAnswered, recordAnswered, skippedCount, textOf, unanswered, usableAnswered, type Answered } from "./answered";
import { Approved, Unapproved } from "./Unapproved";

// Before a run: when claude agents would miss something the person has not
// answered yet, one card with it, asked between Start and the run. What was
// skipped stays behind one quiet line that opens the same card. A run is never
// held back by a read, or a preference, that fails or takes more than a moment.

const WAIT_MS = 1500;

const key = (p: Perms) => [...p.groups.map((g) => `${g.id}:${rulesKey(g.rules)}`), ...p.unapproved.map((r) => `${r.id} ${textOf(r)}`)].join(" ");
const empty = (p: Perms) => !p.groups.length && !p.unapproved.length;

// What a card draws: all of what is missing but what was answered when it opened (seen).
type Open = { perms: Perms; seen: Answered | null; run: boolean };
const shownBy = (perms: Perms, seen: Answered | null) => (seen ? unanswered(perms, seen) : perms);

/** gate answers whether to start the run: true at once with no project to read; card is what to draw meanwhile. */
export function usePreRun(root: string, base: string | undefined) {
  const t = useT();
  const [open, setOpen] = useState<Open | null>(null);
  const resolve = useRef<((go: boolean) => void) | null>(null);
  const answer = useCallback((go: boolean) => {
    const r = resolve.current;
    resolve.current = null;
    setOpen(null);
    r?.(go);
  }, []);
  const shown = useRef<string | null>(null); // the panel's root now, null once it is gone
  useLayoutEffect(() => {
    shown.current = root;
    return () => {
      shown.current = null;
      answer(false);
    };
  }, [root, answer]);
  const gate = useCallback((): true | Promise<boolean> => {
    if (!base) return true;
    return readPermissions(base, WAIT_MS).then((read) => {
      // With nothing to ask, the run starts even if the panel is gone by now.
      const seen = read?.uses_claude ? usableAnswered(root) : null;
      if (!read || !seen || empty(unanswered(read, seen))) return true;
      if (shown.current !== root) return false;
      return new Promise<boolean>((r) => {
        resolve.current = r;
        setOpen({ perms: read, seen, run: true });
      });
    });
  }, [root, base]);

  const project = usePermissions(base ?? "", "");
  useEffect(() => {
    if (base) void reloadPermissions(base);
  }, [base]);
  const answered = project?.uses_claude ? readAnswered(root) : null;
  const skipped = project && answered ? skippedCount(project, answered) : 0;

  const approved = project?.uses_claude ? project.approved.length : 0;

  const card =
    open && base ? (
      <PreRunCard root={root} base={base} open={open} onChange={(perms) => setOpen((o) => o && { ...o, perms })} onAnswer={answer} />
    ) : project && (skipped || approved) ? (
      <button type="button" onClick={() => setOpen({ perms: project, seen: null, run: false })} className="mt-1 max-w-full text-left [overflow-wrap:anywhere] text-muted-fg underline-offset-2 hover:text-fg hover:underline">
        {skipped ? t("perms.skipped", { count: skipped }) : t("perms.approved.line", { count: approved })}
      </button>
    ) : null;
  return { gate, card };
}

function PreRunCard({ root, base, open, onChange, onAnswer }: { root: string; base: string; open: Open; onChange: (p: Perms) => void; onAnswer: (go: boolean) => void }) {
  const t = useT();
  const { seen, run } = open;
  const perms = shownBy(open.perms, seen);
  const [flipped, setFlipped] = useState<Set<string>>(new Set());
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [stale, setStale] = useState(false);
  const running = useRef(false);
  const granted = useRef(new Set<string>()); // approved one by one in this card
  const cancel = useRef<HTMLButtonElement>(null);
  useLayoutEffect(() => cancel.current?.focus(), []); // Enter allows nothing
  const checked = (g: Group) => g.checked !== flipped.has(g.id);
  const chosen = perms.groups.filter(checked).flatMap((g) => g.rules);
  const asked = perms.groups.length > 0 || perms.unapproved.some((r) => !informs(r));

  // An answer, by allowing or not, is remembered; Cancel is none. Before a run,
  // what was shown and not approved is recorded, which forbids it: when that
  // fails the run still starts, and the person is told and asked again.
  const done = async (approved: ReadonlySet<string>) => {
    if (run) {
      const left = [...perms.groups.flatMap((g) => g.rules), ...perms.unapproved.filter((r) => !informs(r))].map((r) => r.id).filter((id) => !approved.has(id) && !granted.current.has(id));
      try {
        await leave(root, left);
      } catch (err) {
        toastError(err, (error) => tr("perms.leave_failed", { error }));
        return onAnswer(true);
      }
    }
    recordAnswered(root, perms);
    onAnswer(true);
  };
  // One answer at a time.
  const answering = async (work: () => Promise<void>) => {
    if (running.current) return;
    running.current = true;
    setBusy(true);
    setError("");
    setStale(false);
    try {
      await work();
    } catch (err) {
      setError(t("perms.failed", { error: errorText(err) }));
    } finally {
      running.current = false;
      setBusy(false);
    }
  };

  const allow = () =>
    answering(async () => {
      // What is granted is what was shown: a list that changed is shown first.
      const fresh = await readPermissions(base, WAIT_MS);
      if (fresh && key({ ...shownBy(fresh, seen), unapproved: [] }) !== key({ ...perms, unapproved: [] })) {
        onChange(fresh);
        if (empty(shownBy(fresh, seen))) return onAnswer(true);
        setStale(true);
        return;
      }
      await grant(root, chosen);
      void reloadPermissions(base);
      await done(new Set(chosen.map((r) => r.id)));
    });
  const skip = () => answering(() => done(new Set()));
  // Opened from the quiet line, there is no run to cancel: closing is enough.
  const close = () => (run ? onAnswer(false) : void done(new Set()));
  const onKeyDown = (e: KeyboardEvent) => {
    if (e.key === "Escape" && !running.current) {
      e.preventDefault();
      close();
    }
  };
  const { problem } = perms;
  return (
    <div role="dialog" aria-labelledby="perms-run-title" aria-describedby="perms-run-body" onKeyDown={onKeyDown} className="mt-2 flex flex-col gap-2 rounded border border-accent/60 bg-accent/10 px-3 py-2">
      <h4 id="perms-run-title" className="font-medium">
        {t(run ? "perms.run.title" : "perms.optional.title")}
      </h4>
      <p id="perms-run-body" className="text-muted-fg">
        {t(run ? "perms.run.body" : "perms.optional.body")}
      </p>
      {perms.groups.length > 0 && (
      <div tabIndex={0} className="max-h-[40vh] overflow-auto">
        <Groups
          groups={perms.groups}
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
      )}
      <Unapproved root={root} base={base} perms={perms} onRead={onChange} onApproved={(ids) => ids.forEach((id) => granted.current.add(id))} />
      {!run && <Approved root={root} base={base} perms={open.perms} onRead={onChange} />}
      {problem && !perms.unapproved.some((r) => !informs(r)) && <ProblemLine problem={problem} />}
      {perms.settings_tracked && <p className="text-muted-fg">{t("perms.tracked")}</p>}
      {run && asked && <p className="text-muted-fg">{t("perms.run.left")}</p>}
      {stale && <p role="status">{t("perms.changed")}</p>}
      {error && (
        <p role="alert" className="break-words text-red-300">
          {error}
        </p>
      )}
      <div className="flex flex-wrap justify-end gap-2">
        <button ref={cancel} type="button" disabled={busy} onClick={close} className={button}>
          {t(run ? "perms.run.cancel" : "perms.optional.close")}
        </button>
        {run && (
          <button type="button" disabled={busy} onClick={() => void skip()} className={button}>
            {t(asked ? "perms.run.skip" : "perms.run.start")}
          </button>
        )}
        {perms.groups.length > 0 && (
          <button type="button" disabled={busy || !!problem || chosen.length === 0} onClick={() => void allow()} className={primary}>
            {busy ? t("perms.working") : t(run ? "perms.run.allow" : "perms.chat.allow")}
          </button>
        )}
      </div>
    </div>
  );
}
