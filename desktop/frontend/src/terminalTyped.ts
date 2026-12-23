import { pasteData } from "./codeToTerminal";
import { t } from "./i18n";
import { toast } from "./toasts";

/**
 * What is typed in a terminal before its shell opens, sent once it does; null
 * once a paste was refused, and then nothing more is kept until it opens.
 */
export type Typed = { current: string | null };

/** Keeps the bytes of a key. */
export function keepKey(typed: Typed, data: string) {
  if (typed.current !== null) typed.current += data;
}

/**
 * Keeps text, typed or pasted, as Send to terminal would write it to a shell
 * that has not turned on bracketed paste: none has yet, and it would run each
 * line as it arrives. So several lines are refused, with everything around
 * them: an Enter typed after them was meant for the whole.
 */
export function keepText(typed: Typed, text: string) {
  if (typed.current === null) return;
  const p = pasteData(text.replace(/\r\n?/g, "\n"), { run: false, bracketed: false });
  if (p.ok) return keepKey(typed, p.data);
  typed.current = null;
  toast("warning", t(p.key));
}
