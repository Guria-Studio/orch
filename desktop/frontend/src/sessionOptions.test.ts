import { describe, expect, it } from "vitest";
import {
  applyStateUpdate,
  checkoutKind,
  contextRing,
  filterChoices,
  flattenChoices,
  isDangerousMode,
  modeMenu,
  modelPill,
  normalizeState,
  type SessionState,
} from "./sessionOptions";

// What claude-agent-acp sends: a model option, an effort option whose levels
// follow the model, a mode option; codex-acp groups its mode choices.
const claude = {
  options: [
    { id: "model", name: "Model", category: "model", type: "select", currentValue: "opus", options: [{ value: "opus", name: "Opus 5.5" }, { value: "sonnet", name: "Sonnet 5", description: "Faster" }] },
    { id: "effort", name: "Effort", category: "thought_level", type: "select", currentValue: "high", options: [{ value: "low", name: "Low" }, { value: "high", name: "High" }] },
    { id: "mode", name: "Mode", category: "mode", type: "select", currentValue: "default", options: [{ value: "default", name: "Default" }, { value: "plan", name: "Plan" }, { value: "bypassPermissions", name: "Bypass permissions" }] },
  ],
  modes: { currentModeId: "default", availableModes: [{ id: "default", name: "Default" }, { id: "plan", name: "Plan" }, { id: "bypassPermissions", name: "Bypass permissions" }] },
};
const codexMode = {
  id: "mode",
  name: "Approval",
  category: "mode",
  type: "select",
  currentValue: "auto",
  options: [
    { group: "safe", name: "Safe", options: [{ value: "read-only", name: "Read only" }, { value: "auto", name: "Auto" }] },
    { group: "danger", name: "Danger", options: [{ value: "full-access", name: "Full access", description: "No sandbox" }] },
  ],
};

describe("flattenChoices", () => {
  it("reads flat and grouped choices, keeping the group's name", () => {
    expect(flattenChoices(claude.options[0].options)).toEqual([
      { value: "opus", name: "Opus 5.5" },
      { value: "sonnet", name: "Sonnet 5", description: "Faster" },
    ]);
    expect(flattenChoices(codexMode.options)).toEqual([
      { value: "read-only", name: "Read only", group: "Safe" },
      { value: "auto", name: "Auto", group: "Safe" },
      { value: "full-access", name: "Full access", description: "No sandbox", group: "Danger" },
    ]);
    expect(flattenChoices(null)).toEqual([]);
    expect(flattenChoices([{ value: "x" }])).toEqual([{ value: "x", name: "x" }]);
  });
});

describe("normalizeState", () => {
  it("takes ChatService's state (or Opened) as the agent reported it", () => {
    const st = normalizeState({ ...claude, usage: { used: 10, size: 100 }, model: "claude-opus-5-5" });
    expect(st.options.map((o) => o.category)).toEqual(["model", "thought_level", "mode"]);
    expect(st.options[0].options[1]).toEqual({ value: "sonnet", name: "Sonnet 5", description: "Faster" });
    expect(st.modes?.currentModeId).toBe("default");
    expect(st.usage).toEqual({ used: 10, size: 100 });
    expect(st.model).toBe("claude-opus-5-5");
    expect(normalizeState(null)).toEqual({ options: [] });
  });
});

describe("applyStateUpdate", () => {
  const start: SessionState = normalizeState({ options: [claude.options[0]], modes: claude.modes });

  it("replaces the options on config_option_update (an effort that was absent appears)", () => {
    const next = applyStateUpdate(start, { sessionUpdate: "config_option_update", configOptions: claude.options });
    expect(next?.options.map((o) => o.category)).toEqual(["model", "thought_level", "mode"]);
    expect(applyStateUpdate(start, { sessionUpdate: "config_option_update", configOptions: [] })?.options).toEqual([]);
  });

  it("moves the current mode on current_mode_update, on the modes and the mode option", () => {
    const full = normalizeState(claude);
    const next = applyStateUpdate(full, { sessionUpdate: "current_mode_update", currentModeId: "plan" })!;
    expect(next.modes?.currentModeId).toBe("plan");
    expect(next.options.find((o) => o.category === "mode")?.currentValue).toBe("plan");
    expect(full.modes?.currentModeId).toBe("default"); // not mutated
  });

  it("keeps the usage and the model _meta names", () => {
    const next = applyStateUpdate(start, { sessionUpdate: "usage_update", used: 50, size: 200, cost: { amount: 0.25, currency: "USD" }, _meta: { "_claude/model": "Opus" } })!;
    expect(next.usage).toEqual({ used: 50, size: 200, cost: { amount: 0.25, currency: "USD" } });
    expect(next.model).toBe("Opus");
  });

  it("is null for an update that changes nothing", () => {
    expect(applyStateUpdate(start, { sessionUpdate: "agent_message_chunk", content: { type: "text", text: "x" } })).toBeNull();
  });
});

describe("modelPill", () => {
  it("names the current model and effort from the agent's options", () => {
    const pill = modelPill(normalizeState(claude))!;
    expect(pill.label).toBe("Opus 5.5 · High");
    expect(pill.readOnly).toBe(false);
    expect(pill.model?.id).toBe("model");
    expect(pill.effort?.id).toBe("effort");
  });

  it("shows the model alone without an effort option", () => {
    expect(modelPill(normalizeState({ options: [claude.options[0]] }))?.label).toBe("Opus 5.5");
    expect(modelPill(normalizeState({ options: [claude.options[0]] }))?.effort).toBeUndefined();
  });

  it("shows a model named only in _meta read-only, and nothing without either", () => {
    expect(modelPill({ options: [], model: "claude-opus-5-5" })).toEqual({ label: "claude-opus-5-5", readOnly: true });
    expect(modelPill({ options: [] })).toBeNull();
  });

  it("falls back to the raw value when the agent names no choice for it", () => {
    const opt = { ...claude.options[0], currentValue: "mystery" };
    expect(modelPill(normalizeState({ options: [opt] }))?.label).toBe("mystery");
  });
});

describe("filterChoices", () => {
  const many = Array.from({ length: 10 }, (_, i) => ({ value: `m${i}`, name: `Model ${i}` }));
  it("matches the name, value or description, case-insensitively", () => {
    expect(filterChoices(many, "model 3").map((c) => c.value)).toEqual(["m3"]);
    expect(filterChoices(many, "M9").map((c) => c.value)).toEqual(["m9"]);
    expect(filterChoices(many, "  ")).toBe(many);
  });
});

describe("modeMenu", () => {
  it("lists the mode option's choices, grouped, with the dangerous ones marked", () => {
    const menu = modeMenu(normalizeState({ options: [codexMode] }))!;
    expect(menu.current).toBe("auto");
    expect(menu.currentName).toBe("Auto");
    expect(menu.groups).toEqual([
      { group: "Safe", modes: [{ id: "read-only", name: "Read only", dangerous: false }, { id: "auto", name: "Auto", dangerous: false }] },
      { group: "Danger", modes: [{ id: "full-access", name: "Full access", description: "No sandbox", dangerous: true }] },
    ]);
  });

  it("falls back to session/new's modes, and is null with neither", () => {
    const menu = modeMenu(normalizeState({ options: [], modes: claude.modes }))!;
    expect(menu.current).toBe("default");
    expect(menu.groups).toEqual([
      { modes: [{ id: "default", name: "Default", dangerous: false }, { id: "plan", name: "Plan", dangerous: false }, { id: "bypassPermissions", name: "Bypass permissions", dangerous: true }] },
    ]);
    expect(modeMenu({ options: [] })).toBeNull();
  });

  it("marks bypass and full-access modes as dangerous", () => {
    expect(isDangerousMode("bypassPermissions")).toBe(true);
    expect(isDangerousMode("full-access")).toBe(true);
    expect(isDangerousMode("auto")).toBe(false);
  });
});

describe("contextRing", () => {
  it("is there only once a usage_update gave the window's size", () => {
    expect(contextRing(undefined)).toBeNull();
    expect(contextRing({ used: 5, size: 0 })).toBeNull();
    expect(contextRing({ used: 50_000, size: 200_000, cost: { amount: 1.5, currency: "USD" } })).toEqual({ fraction: 0.25, used: 50_000, size: 200_000, cost: { amount: 1.5, currency: "USD" } });
    expect(contextRing({ used: 300, size: 200 })?.fraction).toBe(1);
  });
});

describe("checkoutKind", () => {
  it("names a repository's main checkout or a linked worktree", () => {
    expect(checkoutKind({ branch: "main", repo: true, worktree: false })).toBe("main");
    expect(checkoutKind({ branch: "f", repo: true, worktree: true })).toBe("worktree");
    expect(checkoutKind({ branch: "", repo: false, worktree: false })).toBeNull();
    expect(checkoutKind(null)).toBeNull();
  });
});
