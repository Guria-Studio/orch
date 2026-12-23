// What a key typed before xterm.js has loaded sends to the shell
// (shell/Terminal.tsx): the same bytes xterm sends for it, as TerminalPane
// configures it (⌥ is Meta). Pure.
const NAMED: Record<string, string> = {
  Enter: "\r",
  Backspace: "\x7f",
  Tab: "\t",
  Escape: "\x1b",
  Delete: "\x1b[3~",
  ArrowUp: "\x1b[A",
  ArrowDown: "\x1b[B",
  ArrowRight: "\x1b[C",
  ArrowLeft: "\x1b[D",
  Home: "\x1b[H",
  End: "\x1b[F",
};

export type Key = Pick<KeyboardEvent, "key" | "code" | "metaKey" | "ctrlKey" | "altKey" | "shiftKey">;

/** The bytes of a key that is not plain text; null for text, which arrives as input, and for ⌘ chords. */
export function keyData(e: Key): string | null {
  if (e.metaKey) return null;
  if (e.key === "Tab" && e.shiftKey) return "\x1b[Z";
  if (NAMED[e.key]) return NAMED[e.key];
  if (e.ctrlKey && !e.altKey && /^[a-z@[\\\]^_ ]$/i.test(e.key)) return String.fromCharCode(e.key.toUpperCase().charCodeAt(0) & 31);
  // ⌥ with a letter types a symbol on a Mac: the key itself is in `code`.
  const letter = e.altKey && !e.ctrlKey ? /^Key([A-Z])$/.exec(e.code)?.[1] : undefined;
  return letter ? `\x1b${e.shiftKey ? letter : letter.toLowerCase()}` : null;
}
