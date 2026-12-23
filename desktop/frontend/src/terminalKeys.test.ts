import { expect, it } from "vitest";
import { keyData, type Key } from "./terminalKeys";

const key = (k: string, mods: Partial<Key> = {}): Key => ({ key: k, code: "", metaKey: false, ctrlKey: false, altKey: false, shiftKey: false, ...mods });

it.each<[string, Key, string | null]>([
  ["a letter is text, not a key", key("a"), null],
  ["Enter", key("Enter"), "\r"],
  ["Backspace", key("Backspace"), "\x7f"],
  ["Tab", key("Tab"), "\t"],
  ["⇧Tab", key("Tab", { shiftKey: true }), "\x1b[Z"],
  ["Escape", key("Escape"), "\x1b"],
  ["↑", key("ArrowUp"), "\x1b[A"],
  ["⌃C", key("c", { ctrlKey: true, code: "KeyC" }), "\x03"],
  ["⌃[", key("[", { ctrlKey: true }), "\x1b"],
  ["⌃Space", key(" ", { ctrlKey: true }), "\0"],
  ["⌥B, which a Mac types as ∫", key("∫", { altKey: true, code: "KeyB" }), "\x1bb"],
  ["AltGr (⌃⌥ elsewhere) is text", key("@", { altKey: true, ctrlKey: true, code: "KeyQ" }), null],
  ["⌘V is the window's", key("v", { metaKey: true }), null],
  ["⌘Backspace too", key("Backspace", { metaKey: true }), null],
])("%s", (_, e, want) => expect(keyData(e)).toBe(want));
