import { useCallback, useEffect, useRef, useState, type KeyboardEvent } from "react";
import { visible } from "../agentTrust";
import { parseRoot } from "../hosts";
import { useT } from "../i18n";
import "../i18n/runfeed";
import { DETECTED, type RunTrustAsk } from "../runTrust";

/**
 * The run panel's question, one at a time: ask shows it and resolves with the
 * person's answer. A newer question answers the older one no, and so does
 * leaving the panel or its project.
 */
export function useRunTrust(root: string) {
  const [question, setQuestion] = useState<RunTrustAsk | null>(null);
  const resolve = useRef<((allow: boolean) => void) | null>(null);
  const answer = useCallback((allow: boolean) => {
    const r = resolve.current;
    resolve.current = null;
    setQuestion(null);
    r?.(allow);
  }, []);
  const ask = useCallback(
    (q: RunTrustAsk) => {
      answer(false);
      return new Promise<boolean>((r) => {
        resolve.current = r;
        setQuestion(q);
      });
    },
    [answer],
  );
  useEffect(() => () => answer(false), [root, answer]);
  return { question, ask, answer };
}

// The question before a project's own commands first run (runTrust.ts): the
// folder, where the commands run, how many there are and every one of them
// under the key that names it, never cut: the box scrolls. Nothing shown can
// hide or reorder characters (visible()). It says what allowing covers: these
// command lines, not the files they call. As in AgentTrustPrompt, Cancel has
// the focus, so Enter does not allow, and Escape and a click outside are
// Cancel too.
export function RunTrustPrompt({ question: q, where, onAnswer }: { question: RunTrustAsk; where: string; onAnswer: (allow: boolean) => void }) {
  const t = useT();
  const cancel = useRef<HTMLButtonElement>(null);
  useEffect(() => cancel.current?.focus(), [q]);
  const onKeyDown = (e: KeyboardEvent) => {
    if (e.key === "Escape") {
      e.preventDefault();
      onAnswer(false);
    }
  };
  const count = q.commands.filter((c) => c.command).length;
  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/60 backdrop-blur-[2px]" onMouseDown={(e) => e.target === e.currentTarget && onAnswer(false)}>
      <div role="alertdialog" aria-modal="true" aria-labelledby="run-trust-title" aria-describedby="run-trust-body" onKeyDown={onKeyDown} className="w-[560px] max-w-[92vw] rounded-xl border border-line-strong bg-card p-4 text-xs shadow-2xl">
        <h2 id="run-trust-title" className="text-sm font-semibold">
          {t("runtrust.title")}
        </h2>
        <p id="run-trust-body" className="mt-2 max-h-24 overflow-auto break-all text-muted-fg">
          {t("runtrust.body", { folder: visible(parseRoot(q.folder).path), where })}
        </p>
        {count > 0 && (
          <p id="run-trust-count" className="mt-2 text-muted-fg">
            {t("runtrust.count", { count })}
          </p>
        )}
        <ul tabIndex={0} aria-label={t("runtrust.list")} className="mt-2 max-h-[40vh] space-y-2 overflow-auto rounded-md border border-line bg-bg p-2 select-text">
          {q.commands.map((c, i) => (
            <li key={i}>
              <span className="block font-mono text-3xs break-all text-muted-fg">{visible(c.key)}</span>
              {c.key === DETECTED && !c.command ? (
                <span className="block text-fg">{t("runtrust.detected")}</span>
              ) : (
                <code className="block font-mono text-[11px] break-all whitespace-pre-wrap text-fg">{visible(c.command)}</code>
              )}
            </li>
          ))}
        </ul>
        <p className="mt-2 text-muted-fg">{t("runtrust.covers")}</p>
        <p className="mt-2 text-muted-fg">{t("runtrust.remembered")}</p>
        <div className="mt-4 flex justify-end gap-2">
          <button ref={cancel} type="button" onClick={() => onAnswer(false)} className="rounded-md border border-line-strong px-3 py-1.5 hover:bg-white/8">
            {t("runtrust.cancel")}
          </button>
          <button type="button" onClick={() => onAnswer(true)} className="rounded-md bg-amber-600 px-3 py-1.5 font-medium text-white hover:bg-amber-500">
            {t("runtrust.allow")}
          </button>
        </div>
      </div>
    </div>
  );
}
