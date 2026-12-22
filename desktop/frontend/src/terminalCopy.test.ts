import { describe, expect, it } from "vitest";
import { isCopyKey } from "./terminalCopy";

type Mods = Partial<{ type: string; code: string; metaKey: boolean; shiftKey: boolean; altKey: boolean; ctrlKey: boolean }>;

const key = (k: string, mods: Mods = {}) => ({
  type: "keydown",
  key: k,
  code: `Key${k.toUpperCase()}`,
  metaKey: false,
  shiftKey: false,
  altKey: false,
  ctrlKey: false,
  ...mods,
});

describe("isCopyKey", () => {
  it("⌘C is copy, whatever the case of the key", () => {
    expect(isCopyKey(key("c", { metaKey: true }))).toBe(true);
    expect(isCopyKey(key("C", { metaKey: true }))).toBe(true);
  });
  it("only on keydown: its keyup and keypress pass", () => {
    expect(isCopyKey(key("c", { metaKey: true, type: "keyup" }))).toBe(false);
    expect(isCopyKey(key("c", { metaKey: true, type: "keypress" }))).toBe(false);
  });
  it("plain c and ⌃C (the shell's interrupt) are not copy", () => {
    expect(isCopyKey(key("c"))).toBe(false);
    expect(isCopyKey(key("c", { ctrlKey: true }))).toBe(false);
  });
  it("⌘C with ⇧, ⌥ or ⌃ added is another chord", () => {
    expect(isCopyKey(key("C", { metaKey: true, shiftKey: true }))).toBe(false);
    expect(isCopyKey(key("c", { metaKey: true, altKey: true }))).toBe(false);
    expect(isCopyKey(key("c", { metaKey: true, ctrlKey: true }))).toBe(false);
  });
  it("on a non-Latin layout, the C key by its code", () => {
    expect(isCopyKey(key("с", { metaKey: true, code: "KeyC" }))).toBe(true);
  });
  it("on a Latin layout that moves the letters (Dvorak), the letter and not the key's place", () => {
    expect(isCopyKey(key("c", { metaKey: true, code: "KeyI" }))).toBe(true);
    expect(isCopyKey(key("j", { metaKey: true, code: "KeyC" }))).toBe(false);
  });
});
