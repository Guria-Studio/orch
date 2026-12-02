import { describe, expect, it } from "vitest";
import { defaultIndex, filterAgents, lastKnownFrom, parseLastKnown, pickerKey, specFor, splitSpec, usable, withCurrent, type PickerAgent } from "./agentPicker";

const agent = (id: string, name: string, over: Partial<PickerAgent> = {}): PickerAgent => ({ id, name, cli: id, via: "PATH", launch: "npx", chatError: "", terminal: true, ...over });
const claude = agent("claude-acp", "Claude", { cli: "claude" });
const codex = agent("codex-acp", "Codex", { cli: "codex" });
const gemini = agent("gemini", "Gemini", { terminal: false, via: "config" });
const muse = agent("muse-code", "Muse", { cli: "muse", launch: "binary", chatError: "not on PATH" });
const all = [claude, codex, gemini, muse];

describe("usable", () => {
  it("keeps an agent a chat or a terminal can start, drops one neither can", () => {
    expect(usable(claude)).toBe(true);
    expect(usable(gemini)).toBe(true); // chat only
    expect(usable(muse)).toBe(true); // terminal only
    expect(usable(agent("x", "X", { terminal: false, chatError: "npx is not on PATH" }))).toBe(false);
  });
});

describe("filterAgents", () => {
  it("is every usable agent for an empty query", () => {
    expect(filterAgents([...all, agent("dead", "Dead", { terminal: false, chatError: "no" })], "  ")).toEqual(all);
  });
  it("matches the name, the id and the CLI, case-insensitively, every word", () => {
    expect(filterAgents(all, "CLA").map((a) => a.id)).toEqual(["claude-acp"]);
    expect(filterAgents(all, "acp").map((a) => a.id)).toEqual(["claude-acp", "codex-acp"]);
    expect(filterAgents(all, "muse code").map((a) => a.id)).toEqual(["muse-code"]);
    expect(filterAgents(all, "zzz")).toEqual([]);
  });
});

describe("pickerKey", () => {
  const s = { active: 0, count: 3, open: false, details: true };
  it("moves with the arrows, wrapping, and to the ends with Home and End", () => {
    expect(pickerKey({ key: "ArrowDown" }, s).active).toBe(1);
    expect(pickerKey({ key: "ArrowUp" }, s).active).toBe(2);
    expect(pickerKey({ key: "ArrowDown" }, { ...s, active: 2 }).active).toBe(0);
    expect(pickerKey({ key: "End" }, s).active).toBe(2);
    expect(pickerKey({ key: "Home" }, { ...s, active: 2 }).active).toBe(0);
  });
  it("closes the submenu when the selection moves", () => {
    expect(pickerKey({ key: "ArrowDown" }, { ...s, open: true }).open).toBe(false);
  });
  it("opens the submenu with → only when there is something to show, and closes it with ←", () => {
    expect(pickerKey({ key: "ArrowRight" }, s).open).toBe(true);
    expect(pickerKey({ key: "ArrowRight" }, { ...s, details: false }).open).toBe(false);
    expect(pickerKey({ key: "ArrowLeft" }, { ...s, open: true }).open).toBe(false);
  });
  it("starts a chat with Enter and a terminal with ⌘Enter", () => {
    expect(pickerKey({ key: "Enter" }, s).action).toBe("chat");
    expect(pickerKey({ key: "Enter", meta: true }, s).action).toBe("terminal");
  });
  it("closes the submenu first with Escape, then the menu", () => {
    const r = pickerKey({ key: "Escape" }, { ...s, open: true });
    expect(r.open).toBe(false);
    expect(r.action).toBeUndefined();
    expect(pickerKey({ key: "Escape" }, s).action).toBe("close");
  });
  it("does nothing on an empty list but Escape", () => {
    const empty = { active: 0, count: 0, open: false, details: false };
    expect(pickerKey({ key: "ArrowDown" }, empty)).toEqual({ active: 0, open: false, handled: true });
    expect(pickerKey({ key: "Enter" }, empty).action).toBeUndefined();
    expect(pickerKey({ key: "Escape" }, empty).action).toBe("close");
  });
  it("leaves other keys (typing to filter) to the search box", () => {
    expect(pickerKey({ key: "a" }, s).handled).toBe(false);
  });
});

describe("defaultIndex", () => {
  it("is the default agent's row, its model ignored, else the first", () => {
    expect(defaultIndex(all, "codex-acp/gpt-5")).toBe(1);
    expect(defaultIndex(all, "nope")).toBe(0);
    expect(defaultIndex(all, "")).toBe(0);
  });
});

describe("specs", () => {
  it("splits at the first slash and joins back", () => {
    expect(splitSpec("opencode/openrouter/x")).toEqual({ id: "opencode", model: "openrouter/x" });
    expect(splitSpec(" claude-acp ")).toEqual({ id: "claude-acp", model: "" });
    expect(specFor("claude-acp", "opus")).toBe("claude-acp/opus");
    expect(specFor("claude-acp", "")).toBe("claude-acp");
  });
});

const options = [
  { id: "m", name: "Model", category: "model", type: "select", currentValue: "sonnet", options: [{ value: "sonnet", name: "Sonnet" }, { value: "opus", name: "Opus" }] },
  { id: "e", name: "Effort", category: "thought_level", type: "select", currentValue: "medium", options: [{ value: "low", name: "Low" }, { value: "medium", name: "Medium" }] },
  { id: "x", name: "Mode", category: "mode", type: "select", currentValue: "a", options: [{ value: "a", name: "A" }, { value: "b", name: "B" }] },
];

describe("last-known options", () => {
  it("keeps the model and effort choices a session offered, with when", () => {
    expect(lastKnownFrom(options, 1000)).toEqual({
      at: 1000,
      models: [{ value: "sonnet", name: "Sonnet" }, { value: "opus", name: "Opus" }],
      efforts: [{ value: "low", name: "Low" }, { value: "medium", name: "Medium" }],
    });
  });
  it("is nothing when the session offered no real choice", () => {
    expect(lastKnownFrom([], 1)).toBeNull();
    expect(lastKnownFrom([{ ...options[0], options: [{ value: "only", name: "Only" }] }], 1)).toBeNull();
  });
  it("reads back only a well-formed record", () => {
    const rec = lastKnownFrom(options, 5)!;
    expect(parseLastKnown(JSON.stringify(rec))).toEqual(rec);
    expect(parseLastKnown(null)).toBeNull();
    expect(parseLastKnown("{not json")).toBeNull();
    expect(parseLastKnown(JSON.stringify({ at: "x", models: [] }))).toBeNull();
    expect(parseLastKnown(JSON.stringify({ at: 1, models: [{ value: 3 }], efforts: [] }))).toBeNull();
  });
});

describe("withCurrent", () => {
  it("sets one category's current value and leaves the rest", () => {
    const next = withCurrent(options, "model", "opus");
    expect(next[0].currentValue).toBe("opus");
    expect(next[1]).toBe(options[1]);
    expect(options[0].currentValue).toBe("sonnet");
    expect(withCurrent(options, "model", "")).toBe(options);
  });
});
