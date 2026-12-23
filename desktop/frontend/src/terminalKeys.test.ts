// @vitest-environment jsdom
import { afterAll, beforeAll, describe, expect, it, vi } from "vitest";
import { keyData, type Key } from "./terminalKeys";

const key = (k: string, keyCode: number, mods: Partial<Key> = {}): Key => ({
  key: k,
  code: "",
  keyCode,
  metaKey: false,
  ctrlKey: false,
  altKey: false,
  shiftKey: false,
  ...mods,
});

describe("text and what is not sent", () => {
  it.each<[string, Key, string | null]>([
    ["a letter is text, not a key", key("a", 65), null],
    ["AltGr (⌃⌥ elsewhere) is text", key("@", 81, { altKey: true, ctrlKey: true, code: "KeyQ" }), null],
    ["⌥ itself", key("Alt", 18, { altKey: true }), null],
    ["⌘V is the window's", key("v", 86, { metaKey: true }), null],
    ["⌘Backspace too", key("Backspace", 8, { metaKey: true }), null],
    ["PageUp is not sent", key("PageUp", 33), null],
    ["F1 is not sent", key("F1", 112), null],
    ["⌃1 is not sent", key("1", 49, { ctrlKey: true }), null],
    ["⌥1 is not sent as the symbol it types", key("¡", 49, { altKey: true, code: "Digit1" }), ""],
    ["an input method's Enter is taken, not sent", key("Enter", 229), ""],
    ["an input method's Escape too", key("Escape", 229), ""],
    ["a letter an input method takes is left to it", key("n", 229), null],
    ["an accent ⌥ starts on a key with no letter is not sent", key("Dead", 229, { altKey: true, code: "Digit6" }), ""],
  ])("%s", (_, e, want) => expect(keyData(e, true)).toBe(want));
});

// The rest against xterm.js itself, set as TerminalPane sets it: the keys on
// its own textarea, and what it says it would send.
describe.each([
  ["on a Mac", true],
  ["elsewhere", false],
])("sends what xterm sends, %s", (_, mac) => {
  let press: (k: Key) => string;
  beforeAll(async () => {
    vi.stubGlobal("matchMedia", () => ({ matches: false, addListener() {}, removeListener() {} }));
    const { Terminal } = await import("@xterm/xterm");
    const t = new Terminal({ macOptionIsMeta: true });
    // xterm reads the platform once, as it loads.
    const core = (t as unknown as { _core: { browser: { isMac: boolean } } })._core;
    core.browser = { ...core.browser, isMac: mac };
    const el = document.body.appendChild(document.createElement("div"));
    t.open(el);
    let sent = "";
    t.onData((d) => (sent += d));
    press = (k) => {
      sent = "";
      t.textarea!.dispatchEvent(new KeyboardEvent("keydown", { ...k, bubbles: true, cancelable: true }));
      return sent;
    };
  });
  afterAll(() => void vi.unstubAllGlobals());

  const NAMED: [string, number][] = [
    ["Enter", 13],
    ["Backspace", 8],
    ["Tab", 9],
    ["Escape", 27],
    ["Delete", 46],
    ["ArrowUp", 38],
    ["ArrowDown", 40],
    ["ArrowRight", 39],
    ["ArrowLeft", 37],
    ["Home", 36],
    ["End", 35],
  ];
  const MODS = [0, 1, 2, 3, 4, 5, 6, 7].map((m) => ({ shiftKey: Boolean(m & 1), altKey: Boolean(m & 2), ctrlKey: Boolean(m & 4) }));
  const name = (e: Key) => `${e.ctrlKey ? "⌃" : ""}${e.altKey ? "⌥" : ""}${e.shiftKey ? "⇧" : ""}${e.key}`;
  const keys: Key[] = [
    ...NAMED.flatMap(([k, c]) => MODS.map((m) => key(k, c, m))),
    ...["a", "c", "d", "z"].map((l) => key(l, l.toUpperCase().charCodeAt(0), { ctrlKey: true })),
    key("с", 67, { ctrlKey: true, code: "KeyC" }), // ⌃C on a Cyrillic layout
    key(" ", 32, { ctrlKey: true }),
    key("[", 219, { ctrlKey: true }),
    key("\\", 220, { ctrlKey: true }),
    key("]", 221, { ctrlKey: true }),
    key("_", 189, { ctrlKey: true, shiftKey: true }),
    key("@", 50, { ctrlKey: true, shiftKey: true }),
    key("∫", 66, { altKey: true, code: "KeyB" }), // ⌥B, which a Mac types as ∫
    key("ı", 66, { altKey: true, shiftKey: true, code: "KeyB" }),
    key(" ", 32, { altKey: true }),
  ];
  if (mac) keys.push(key("Dead", 229, { altKey: true, code: "KeyE" })); // ⌥E starts an accent
  it.each(keys.map((e) => [name(e), e] as const))("%s", (_name, e) => {
    const want = press(e);
    expect(want).not.toBe(""); // xterm does send it: this compares something
    expect(keyData(e, mac)).toBe(want);
  });
});
