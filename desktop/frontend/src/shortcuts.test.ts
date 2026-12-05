import { describe, expect, it } from "vitest";
import { globalShortcut } from "./shortcuts";

const key = (k: string, mods: Partial<{ metaKey: boolean; shiftKey: boolean; altKey: boolean; ctrlKey: boolean }> = {}) => ({
  key: k,
  metaKey: false,
  shiftKey: false,
  altKey: false,
  ctrlKey: false,
  ...mods,
});

describe("globalShortcut", () => {
  it("⌘P is quick open, whatever the case of the key", () => {
    expect(globalShortcut(key("p", { metaKey: true }))).toBe("quickOpen");
    expect(globalShortcut(key("P", { metaKey: true }))).toBe("quickOpen");
  });
  it("⇧⌘F is search (the key arrives upper case)", () => {
    expect(globalShortcut(key("F", { metaKey: true, shiftKey: true }))).toBe("search");
    expect(globalShortcut(key("f", { metaKey: true, shiftKey: true }))).toBe("search");
  });
  it("is null for ⌥⌘P, ⌘F, ⌘K, ⇧⌘P, ⌥⇧⌘F and a plain p", () => {
    expect(globalShortcut(key("p", { metaKey: true, altKey: true }))).toBeNull();
    expect(globalShortcut(key("f", { metaKey: true }))).toBeNull();
    expect(globalShortcut(key("k", { metaKey: true }))).toBeNull();
    expect(globalShortcut(key("P", { metaKey: true, shiftKey: true }))).toBeNull();
    expect(globalShortcut(key("F", { metaKey: true, shiftKey: true, altKey: true }))).toBeNull();
    expect(globalShortcut(key("p"))).toBeNull();
  });
});
