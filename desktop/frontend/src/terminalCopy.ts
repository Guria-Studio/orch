// ⌘C in a terminal tab. The app menu's Copy sends WebKit a native copy, which
// fires no DOM copy event while the focus sits in xterm's empty textarea (its
// selection is drawn, not a DOM one), and that event is the only way xterm
// copies. So the view copies xterm's selection on the key itself.

type Keys = Pick<KeyboardEvent, "type" | "key" | "code" | "metaKey" | "ctrlKey" | "altKey" | "shiftKey">;

/**
 * The keydown of ⌘ and one letter alone (⇧, ⌥ or ⌃ added makes it another
 * chord). The letter decides on a Latin layout, so Dvorak's ⌘C is where its C
 * is; a non-Latin one falls back to the key's place (code KeyC).
 */
function isCommand(e: Keys, letter: "a" | "c"): boolean {
  if (e.type !== "keydown" || !e.metaKey || e.ctrlKey || e.altKey || e.shiftKey) return false;
  const k = e.key.toLowerCase();
  return /^[a-z]$/.test(k) ? k === letter : e.code === `Key${letter.toUpperCase()}`;
}

export const isCopyKey = (e: Keys): boolean => isCommand(e, "c");
export const isSelectAllKey = (e: Keys): boolean => isCommand(e, "a");
