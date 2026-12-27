import { useEffect, useRef, useState } from "react";
import { Check, Copy, Play, SquareTerminal } from "lucide-react";
import { copyOrSay } from "../clipboard";
import { commandOf, isShell, needsConfirm, sanitize } from "../codeToTerminal";
import { asks } from "../confirmPrefs";
import { useT } from "../i18n";
import { Code } from "./Code";

// A code block in a chat (Markdown's codeBlock, given only by Thread): Copy on
// every block, always on screen; on a shell's (bash, sh, zsh, shell, console
// or no language) Send to terminal and Run too, shown on hover and on focus, as
// a message's Actions are. Run asks first, inline, showing exactly what it will
// write, when the command has several lines (unless Settings turned that
// off) or control characters (codeToTerminal.ts says what is written and why).
export function ChatCodeBlock({ code, lang, onTerminal }: { code: string; lang: string | null; onTerminal?: (text: string, run: boolean) => void }) {
  const t = useT();
  const [copied, setCopied] = useState(false);
  const [asking, setAsking] = useState(false);
  const cancel = useRef<HTMLButtonElement>(null);
  useEffect(() => {
    if (asking) cancel.current?.focus();
  }, [asking]);
  const shell = isShell(lang) && !!onTerminal;
  const command = commandOf(code, lang);
  const clean = sanitize(command);
  const copy = () =>
    void copyOrSay(code).then((ok) => {
      if (!ok) return;
      setCopied(true);
      setTimeout(() => setCopied(false), 1500);
    });
  const run = () => (needsConfirm(command, { lines: asks("codeRun") }) ? setAsking(true) : onTerminal?.(command, true));
  const btn = "rounded p-1 hover:bg-white/8 hover:text-fg";
  return (
    <div className="group/code not-prose relative my-3">
      <div className="overflow-x-auto rounded-lg border border-line bg-[#0d1117] p-3">
        <Code code={code} lang={lang} />
      </div>
      <div
        role="toolbar"
        aria-label={t("chat.code.actions")}
        className="absolute top-1.5 right-1.5 flex items-center gap-0.5 rounded-md bg-[#0d1117]/90 text-muted-fg"
      >
        <button type="button" aria-label={t(copied ? "common.copied" : "common.copy")} title={t("common.copy")} onClick={copy} className={btn}>
          {copied ? <Check className="size-3.5 text-emerald-500" /> : <Copy className="size-3.5" />}
        </button>
        {shell && (
          <span className="flex items-center gap-0.5 opacity-0 transition-opacity group-hover/code:opacity-100 group-focus-within/code:opacity-100">
            <button type="button" aria-label={t("chat.code.send")} title={t("chat.code.send")} onClick={() => onTerminal?.(command, false)} className={btn}>
              <SquareTerminal className="size-3.5" />
            </button>
            <button type="button" aria-label={t("chat.code.run")} title={t("chat.code.run")} onClick={run} className={btn}>
              <Play className="size-3.5" />
            </button>
          </span>
        )}
      </div>
      {asking && (
        <div role="alertdialog" aria-labelledby="code-run-title" className="mt-1.5 flex flex-col gap-1.5 rounded-md border border-amber-500/30 bg-amber-300/10 p-2 text-xs">
          <span id="code-run-title" className="font-medium text-amber-300">
            {t("chat.code.confirm_title")}
          </span>
          {clean.text.includes("\n") && <span>{t("chat.code.confirm_lines")}</span>}
          {clean.stripped && <span>{t("chat.code.confirm_control")}</span>}
          <pre className="max-h-60 overflow-auto rounded bg-black/40 p-2 font-mono whitespace-pre-wrap">{clean.text}</pre>
          <span className="flex gap-2">
            <button ref={cancel} type="button" className="rounded border border-line-strong px-2 py-0.5 hover:bg-white/8" onClick={() => setAsking(false)}>
              {t("common.cancel")}
            </button>
            <button
              type="button"
              className="rounded bg-red-600 px-2 py-0.5 font-medium text-white hover:bg-red-500"
              onClick={() => {
                setAsking(false);
                onTerminal?.(command, true);
              }}
            >
              {t("chat.code.confirm_run")}
            </button>
          </span>
        </div>
      )}
    </div>
  );
}
