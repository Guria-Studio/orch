import { useEffect, useRef, useState, type KeyboardEvent } from "react";
import { Files } from "../../bindings/github.com/Guria-Studio/orch/desktop";
import { useT } from "../i18n";
import { toast, toastError } from "../toasts";
import { isHeld } from "./perms/rows";

const SETTINGS = ".claude/settings.json";

// The question before a task's refused tool calls are allowed (Tasks.tsx's
// Allow…): the calls claude refused, as the run recorded them, and the rules
// orch proposes for them (desktop/claudeperms.go: one `Bash(<program>:*)` per
// program, a file alone, other tools by name, never a blanket rule), checked
// only for tools that are neither a command nor a file: orch says nothing here
// about what a command reaches, so the person decides. Allow adds the ones still checked to permissions.allow
// in the folder's .claude/settings.json — on its server, for a server's
// folder — keeping everything else. Cancel, Escape or a click outside writes
// nothing; Cancel has the focus, so Enter writes nothing either.
export function AllowClaudeDialog({ root, taskId, calls, onAllowed, onClose }: { root: string; taskId: string; calls: string[]; onAllowed?: (rules: string[]) => void; onClose: () => void }) {
  const t = useT();
  const [rules, setRules] = useState<string[] | null>(null);
  const [off, setOff] = useState<Set<string>>(new Set());
  const [busy, setBusy] = useState(false);
  const cancel = useRef<HTMLButtonElement>(null);

  useEffect(() => {
    let live = true;
    Files.ClaudeAllowProposal(calls).then(
      (r) => {
        if (!live) return;
        setOff(new Set((r ?? []).filter((rule) => isHeld({ rule, asked: 1 }))));
        setRules(r ?? []);
      },
      (err) => {
        if (!live) return;
        toastError(err, t("tasks.allow.failed"));
        onClose();
      },
    );
    return () => {
      live = false;
    };
    // The calls are the card's; a new card opens a new dialog.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);
  useEffect(() => cancel.current?.focus(), []);

  const chosen = (rules ?? []).filter((r) => !off.has(r));
  const leave = () => {
    if (!busy) onClose();
  };
  const toggle = (rule: string) =>
    setOff((s) => {
      const next = new Set(s);
      if (!next.delete(rule)) next.add(rule);
      return next;
    });
  const allow = async () => {
    setBusy(true);
    try {
      const added = (await Files.AllowClaude(root, chosen)) ?? [];
      toast("success", added.length ? t("tasks.allow.added", { count: added.length, file: SETTINGS }) : t("tasks.allow.already", { file: SETTINGS }));
      onAllowed?.(chosen);
      onClose();
    } catch (err) {
      toastError(err, t("tasks.allow.failed"));
      setBusy(false);
    }
  };
  const onKeyDown = (e: KeyboardEvent) => {
    if (e.key === "Escape") {
      e.preventDefault();
      leave();
    }
  };

  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/60 backdrop-blur-[2px]" onMouseDown={(e) => e.target === e.currentTarget && leave()}>
      <div
        role="dialog"
        aria-modal="true"
        aria-labelledby="allow-title"
        onKeyDown={onKeyDown}
        className="flex max-h-[88vh] w-[560px] max-w-[94vw] flex-col rounded-xl border border-line-strong bg-card p-4 text-left shadow-2xl"
      >
        <h2 id="allow-title" className="text-sm font-semibold">
          {t("tasks.allow.title", { task: taskId })}
        </h2>
        <div className="mt-3 min-h-0 space-y-3 overflow-auto text-xs">
          <p className="text-muted-fg">{t("tasks.allow.calls", { count: calls.length })}</p>
          <ul className="space-y-1">
            {calls.map((c) => (
              <li key={c} className="rounded-md border border-line bg-bg p-2 font-mono text-[11px] break-all text-fg select-text">
                {c}
              </li>
            ))}
          </ul>
          {rules === null ? (
            <p className="text-muted-fg">{t("tasks.allow.loading")}</p>
          ) : rules.length === 0 ? (
            <p className="rounded-md border border-amber-600/50 bg-amber-600/10 p-2 text-fg">{t("tasks.allow.none", { file: SETTINGS })}</p>
          ) : (
            <>
              <p className="text-muted-fg">{t("tasks.allow.rules", { file: SETTINGS })}</p>
              <ul className="space-y-1">
                {rules.map((r) => (
                  <li key={r}>
                    <label className="flex items-center gap-2 font-mono text-[11px]">
                      <input type="checkbox" name={r} checked={!off.has(r)} disabled={busy} onChange={() => toggle(r)} className="accent-accent" />
                      {r}
                    </label>
                  </li>
                ))}
              </ul>
              <p className="text-muted-fg">{t("tasks.allow.hint")}</p>
            </>
          )}
        </div>
        <div className="mt-4 flex justify-end gap-2">
          <button ref={cancel} type="button" disabled={busy} onClick={leave} className="rounded-md border border-line-strong px-3 py-1.5 text-xs hover:bg-white/8 disabled:opacity-60">
            {t("tasks.allow.cancel")}
          </button>
          {rules && rules.length > 0 && (
            <button
              type="button"
              disabled={busy || chosen.length === 0}
              onClick={() => void allow()}
              className="rounded-md bg-accent px-3 py-1.5 text-xs font-medium text-white hover:bg-accent/90 disabled:opacity-60"
            >
              {t("tasks.allow.confirm", { count: chosen.length })}
            </button>
          )}
        </div>
      </div>
    </div>
  );
}
