// What a key typed before xterm.js has loaded sends to the shell
// (shell/Terminal.tsx): the bytes xterm sends for it, as TerminalPane
// configures it (⌥ is Meta). terminalKeys.test.ts compares the two. Pure.
//
// Fewer keys than xterm's: Enter, Backspace, Tab, Escape, Delete, the arrows,
// Home and End with any of ⇧⌥⌃, and ⌃ or ⌥ with a letter, Space and a few
// signs. The rest is not sent, never sent as something else: PageUp, PageDown,
// Insert, the function keys, ⌃ or ⌥ with a digit or another sign, ⌃⌥ with a
// letter, and every ⌘ chord.

const CURSOR: Record<string, string> = { ArrowUp: "A", ArrowDown: "B", ArrowRight: "C", ArrowLeft: "D", Home: "H", End: "F" };

const SHIFT = 1;
const ALT = 2;
const CTRL = 4;

const onMac = () => navigator.platform.startsWith("Mac");

export type Key = Pick<KeyboardEvent, "key" | "code" | "keyCode" | "metaKey" | "ctrlKey" | "altKey" | "shiftKey">;

/**
 * The bytes of a key that is not plain text; "" for one to take without sending
 * anything; null for one to leave alone: text, which arrives as input, and what
 * is the window's.
 */
export function keyData(e: Key, mac = onMac()): string | null {
  if (e.metaKey) return null;
  const named = namedKey(e, mac);
  // 229: an input method used the key. WebKit sends the Enter that confirms a
  // composition after compositionend, so isComposing does not tell. On a Mac
  // ⌥ is Meta first, an accent never.
  if (e.keyCode === 229 && !(mac && e.altKey)) return named === null ? null : "";
  if (named !== null) return named;
  // By keyCode, as xterm does, so ⌃C is ⌃C on a Cyrillic layout too.
  const c = e.keyCode;
  const letter = c >= 65 && c <= 90;
  if (e.ctrlKey) {
    if (e.altKey) return null; // AltGr types text
    if (e.key === "_") return "\x1f";
    if (e.key === "@") return "\0";
    if (e.shiftKey) return null;
    if (letter) return String.fromCharCode(c - 64);
    if (c === 32) return "\0";
    return c >= 219 && c <= 221 ? String.fromCharCode(c - 192) : null; // [ \ ]
  }
  if (!e.altKey) return null;
  // ⌥ types a symbol or starts an accent on a Mac: the key itself is sent, or nothing.
  const dead = mac && e.key === "Dead";
  const typed = letter ? String.fromCharCode(c) : dead ? /^Key([A-Z])$/.exec(e.code)?.[1] : undefined;
  if (typed) return `\x1b${e.shiftKey ? typed : typed.toLowerCase()}`;
  if (c === 32) return "\x1b ";
  return e.key.length === 1 || dead ? "" : null;
}

function namedKey(e: Key, mac: boolean): string | null {
  const esc = e.altKey ? "\x1b" : "";
  if (e.key === "Enter") return `${esc}\r`;
  if (e.key === "Backspace") return esc + (e.ctrlKey ? "\b" : "\x7f");
  if (e.key === "Tab") return e.shiftKey ? "\x1b[Z" : "\t";
  if (e.key === "Escape") return `${esc}\x1b`;
  let mods = (e.shiftKey ? SHIFT : 0) | (e.altKey ? ALT : 0) | (e.ctrlKey ? CTRL : 0);
  if (e.key === "Delete") return mods ? `\x1b[3;${mods + 1}~` : "\x1b[3~";
  const final = CURSOR[e.key];
  if (!final) return null;
  // ⌥ and an arrow moves by words, spelled differently off a Mac.
  if (mods === ALT && e.key.startsWith("Arrow")) {
    if (!mac) mods = CTRL;
    else if (final === "D" || final === "C") return final === "D" ? "\x1bb" : "\x1bf";
  }
  return mods ? `\x1b[1;${mods + 1}${final}` : `\x1b[${final}`;
}
