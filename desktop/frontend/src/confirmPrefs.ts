import type { Prefs } from "./models";

// The confirmations the person can turn off (Settings > General >
// Confirmations), saved in the prefs (desktop.json) and applied when they
// load, as the language is. Each asks unless turned off, so an older file
// asks as the app always did. Only these two are switchable: the others
// guard against losing work (unsaved edits, Discard, a server's Trash) or
// against a spend or an exposure the plans forbid in one click (the chat's
// Run of an estimate, arch 004 D9; a share; a server's removal or upgrade).

type Saved = Partial<Pick<Prefs, "confirmCodeRunOff" | "confirmWorktreeWriteOff">>;

let state = { codeRun: true, worktreeWrite: true };

export type ConfirmKind = keyof typeof state;

export function applyConfirmPrefs(p: Saved | undefined): void {
  state = { codeRun: !p?.confirmCodeRunOff, worktreeWrite: !p?.confirmWorktreeWriteOff };
}

/** Whether the app asks before this kind of action. */
export function asks(kind: ConfirmKind): boolean {
  return state[kind];
}
