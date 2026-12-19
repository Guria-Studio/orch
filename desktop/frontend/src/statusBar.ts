// What every footer item shares: the CLIs it knows, the switchable items, the
// slots and their order, which survive a narrow window, and the warning level.
// Pure: no DOM, no bindings (docs/arch/006-status-bar.md, C2).

// = desktop/usage.go knownCLIs.
export const KNOWN_CLIS = ["claude", "codex", "agy", "opencode", "gemini", "muse", "pi"] as const;

// The items Settings › Status bar can switch off (the update notice has none).
export type StatusBarSwitch = "tasks" | "quota" | "agents" | "spend" | "server" | "terminals" | "branch" | "ports" | "projects" | "refresh";

export type Slot = "running" | "update" | "server" | "quota" | "branch" | "spend" | "ports" | "agents" | "terminals" | "refresh" | "done" | "projects";

// Highest first: a narrow window drops slots from the end.
export const PRIORITY: readonly Slot[] = ["running", "update", "server", "quota", "branch", "spend", "ports", "agents", "terminals", "refresh", "done", "projects"];

// Left to right, as drawn.
export const ORDER: readonly Slot[] = ["running", "done", "server", "branch", "terminals", "update", "quota", "spend", "agents", "ports", "refresh", "projects"];

// Never moved to the "more" menu.
export const NEVER_HIDDEN: readonly Slot[] = ["running", "update"];

export type Level = "ok" | "near" | "at";

// The panel's thresholds (ringColor): amber from 70 %, red from 90 %.
export const level = (pct: number): Level => (pct >= 90 ? "at" : pct >= 70 ? "near" : "ok");
