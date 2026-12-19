import { describe, expect, it } from "vitest";
import { terminalTarget } from "./footerActions";
import { tabKey, type Tab } from "./tabs";

const term = (id: string, root: string, extra: { remote?: string; agent?: string } = {}): Tab => ({ kind: "terminal", id, root, ...extra });
const newId = () => "fresh";

describe("terminalTarget", () => {
  it("is the last-used terminal of the root while it is still open", () => {
    const a = term("a", "/r");
    const b = term("b", "/r");
    expect(terminalTarget([a, b], { "/r": tabKey(a) }, "/r", newId)).toBe(a);
  });

  it("is a new terminal tab in the root when the last-used one is gone or none was used", () => {
    const b = term("b", "/r");
    expect(terminalTarget([b], { "/r": "terminal:gone" }, "/r", newId)).toEqual({ kind: "terminal", id: "fresh", root: "/r" });
    expect(terminalTarget([b], {}, "/r", newId)).toEqual({ kind: "terminal", id: "fresh", root: "/r" });
  });

  it("ignores terminal tabs of other roots and remote ones", () => {
    const other = term("o", "/other");
    const remote = term("r", "/r", { remote: "ab12cd34:s1" });
    const lastTerminal = { "/r": tabKey(remote), "/other": tabKey(other) };
    expect(terminalTarget([other, remote], lastTerminal, "/r", newId)).toEqual({ kind: "terminal", id: "fresh", root: "/r" });
    expect(terminalTarget([other], { "/r": tabKey(other) }, "/r", newId).root).toBe("/r");
  });
});
