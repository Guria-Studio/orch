import { useCallback, useLayoutEffect, useRef, useState, type KeyboardEvent } from "react";
import { visible } from "../agentTrust";
import { parseRoot } from "../hosts";
import { useT } from "../i18n";
import "../i18n/runfeed";
import { DETECTED, type RunTrustAsk } from "../runTrust";

/**
 * The run panel's question, one at a time: ask shows it and resolves with the
 * person's answer. It is about root, the project whose start asked: the panel
 * is kept when the project beside it changes, so ask answers no at once when
 * the panel shows another one by then or is gone, and a question that is open
 * is answered no when either happens. question.folder is that root, whatever
 * the refusal said, so what is shown and what is allowed are the same folder.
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
  const shown = useRef<string | null>(null); // the panel's root now, null once it is gone
  const ask = useCallback(
    (q: RunTrustAsk) => {
      if (shown.current !== root) return Promise.resolve(false);
      answer(false);
      return new Promise<boolean>((r) => {
        resolve.current = r;
        setQuestion({ ...q, folder: root });
      });
    },
    [root, answer],
  );
  // Layout: a refusal cannot arrive between the panel's new root and this.
  useLayoutEffect(() => {
    shown.current = root;
    return () => {
      shown.current = null;
      answer(false);
    };
  }, [root, answer]);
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
  useLayoutEffect(() => cancel.current?.focus(), [q]); // before the question is seen: no key reaches what is behind it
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
        <p id="run-trust-body" className="mt-2 max-h-24 overflow-auto [overflow-wrap:anywhere] text-muted-fg">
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
