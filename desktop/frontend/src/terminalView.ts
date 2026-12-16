import { hostOf, qualify } from "./hosts";
import { canAct, type ServersState } from "./servers";

// What a remote terminal tab shows (docs/arch/002-remote-workspace.md C12,
// D21): the server's name as its label, a marker where output was skipped, why
// a session ended, and the refusal to send keystrokes while its server is not
// connected. Pure: the view turns the keys into text with t().

/** The subset of the Go side's "terminal" event this module reads. */
export type TermEvent = { id: string; data?: string; exit?: boolean; gap?: number; code?: number | null; reason?: string };

export type Msg = { key: string; params?: Record<string, string | number> };

/** What to draw, in order: a note in the dim style, or output bytes (base64). */
export type Part = ({ kind: "gap" | "exit" } & Msg) | { kind: "data"; data: string };

const EXIT_KEYS = new Set(["exited", "signal", "closed", "daemon_restarted", "server_restarted"]);

/** The note for how a session ended; an unknown reason reads as closed. */
export function exitMsg(reason: string | undefined, code?: number | null): Msg {
  const r = reason && EXIT_KEYS.has(reason) ? reason : "closed";
  const params: Msg["params"] = r === "exited" ? { code: code ?? 0 } : r === "signal" ? { signal: code ?? 0 } : undefined;
  return { key: `remote.terminal.exit.${r}`, params };
}

/**
 * One event as the parts to draw. A gap comes first, so the marker sits where
 * the bytes were skipped, before the data that follows it. A local terminal's
 * exit has no reason: it keeps the plain "exited" text, so `local` says so.
 */
export function eventParts(e: TermEvent): Part[] {
  const out: Part[] = [];
  if (e.gap && e.gap > 0) out.push({ kind: "gap", key: "remote.terminal.gap", params: { bytes: e.gap } });
  if (e.data) out.push({ kind: "data", data: e.data });
  if (e.exit) out.push({ kind: "exit", ...(e.reason ? exitMsg(e.reason, e.code) : { key: "shell.terminal.exited" }) });
  return out;
}

/** A remote tab's label: the server's name (or its target), never the raw id. */
export function remoteLabel(server: string, s: ServersState): string {
  const srv = s.servers.find((x) => x.id === server);
  return srv?.name || srv?.target || server;
}

export type InputGate = { ok: true } | { ok: false; code: "remote.offline"; params: { server: string; state: string; since: string } };

/** Whether keystrokes may go to the terminal's server now (FR-33). */
export function inputGate(server: string, s: ServersState): InputGate {
  return canAct(qualify(server, "/"), s);
}

/** The offline notice's text key and params, or null while the server is connected. */
export function offlineNotice(server: string, s: ServersState): Msg | null {
  const g = inputGate(server, s);
  if (g.ok) return null;
  return { key: "remote.offline.notice", params: { server: g.params.server, since: g.params.since } };
}

/** True for a server's terminal id, <server-id>:<id> (8 lowercase hex, as desktop/router.go reads it). */
export function isRemoteId(id: string): boolean {
  return /^[0-9a-f]{8}:./.test(id);
}

/**
 * The server a terminal tab runs on: its remote id's, else its folder's when
 * the folder is on a server (Terminals.Open routes it there), else "" for
 * this Mac.
 */
export function terminalServer(root: string, remoteId?: string): string {
  if (remoteId) return remoteId.split(":")[0];
  const host = hostOf(root);
  return host === "local" ? "" : host;
}
