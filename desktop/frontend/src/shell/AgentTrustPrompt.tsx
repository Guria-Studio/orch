import { useEffect, useRef, useSyncExternalStore, type KeyboardEvent } from "react";
import { trustPrompt, visible, type TrustStore } from "../agentTrust";
import { useT } from "../i18n";

// The question before a folder's own agent command first runs (agentTrust.ts):
// the folder, the agent and the exact command, word for word as it will run;
// the files in the folder it runs, which allowing trusts too and a git pull
// can change; and orch's own agent of that id, when the folder replaces one.
// Nothing shown can hide or reorder characters: the Go side escapes the
// command and files, visible() the folder and the agent id. Cancel has the
// focus, so Enter does not allow; Escape and a click outside are Cancel too.
export function AgentTrustPrompt({ store = trustPrompt }: { store?: TrustStore }) {
  const t = useT();
  const q = useSyncExternalStore(store.subscribe, store.snapshot);
  const cancel = useRef<HTMLButtonElement>(null);
  useEffect(() => {
    if (q) cancel.current?.focus();
  }, [q]);
  // The window crashed: the start that waits for the answer is the old one's,
  // and its agent would show in none.
  useEffect(() => () => store.answer(false), [store]);
  if (!q) return null;
  const onKeyDown = (e: KeyboardEvent) => {
    if (e.key === "Escape") {
      e.preventDefault();
      store.answer(false);
    }
  };
  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/60 backdrop-blur-[2px]" onMouseDown={(e) => e.target === e.currentTarget && store.answer(false)}>
      <div role="alertdialog" aria-modal="true" aria-labelledby="agent-trust-title" aria-describedby="agent-trust-body" onKeyDown={onKeyDown} className="w-[480px] max-w-[92vw] rounded-xl border border-line-strong bg-card p-4 shadow-2xl">
        <h2 id="agent-trust-title" className="text-sm font-semibold">
          {t("chat.trust.title")}
        </h2>
        <div id="agent-trust-body" className="mt-2 space-y-2 text-xs">
          <p className="break-all text-muted-fg">{t("chat.trust.body", { folder: visible(q.folder), agent: visible(q.agent) })}</p>
          {q.shadows ? <p className="rounded-md border border-amber-600/50 bg-amber-600/10 p-2 text-fg">{t("chat.trust.shadows", { agent: visible(q.agent), name: visible(q.shadows) })}</p> : null}
          <p className="text-muted-fg">{t("chat.trust.command")}</p>
          <pre className="max-h-40 overflow-auto rounded-md border border-line bg-bg p-2 font-mono text-[11px] whitespace-pre-wrap break-all text-fg select-text">{visible(q.command)}</pre>
          {q.files?.length ? (
            <>
              <p className="text-muted-fg">{t("chat.trust.files")}</p>
              <pre className="max-h-24 overflow-auto rounded-md border border-line bg-bg p-2 font-mono text-[11px] whitespace-pre-wrap break-all text-fg select-text">{q.files.map(visible).join("\n")}</pre>
            </>
          ) : null}
          <p className="text-muted-fg">{t("chat.trust.remembered")}</p>
        </div>
        <div className="mt-4 flex justify-end gap-2">
          <button ref={cancel} type="button" onClick={() => store.answer(false)} className="rounded-md border border-line-strong px-3 py-1.5 text-xs hover:bg-white/8">
            {t("chat.trust.cancel")}
          </button>
          <button type="button" onClick={() => store.answer(true)} className="rounded-md bg-amber-600 px-3 py-1.5 text-xs font-medium text-white hover:bg-amber-500">
            {t("chat.trust.allow")}
          </button>
        </div>
      </div>
    </div>
  );
}
