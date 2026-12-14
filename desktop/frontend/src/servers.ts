import { parseRoot } from "./hosts";

// The servers the page knows, kept by reducing the Go side's "server" events
// (docs/arch/002-remote-workspace.md C12). Pure.

import type { ServerInfo } from "./models";
export type { ServerInfo };

// The Go side types state and step as plain strings; these are the values it
// sends (desktop/servers.go).
export type ConnState = "connecting" | "connected" | "reconnecting" | "offline";

export type ServersState = { servers: ServerInfo[] };

export const initialServers: ServersState = { servers: [] };

// A "server" event carries the whole ServerInfo: it adds the server or
// replaces its entry, keeping the order servers first appeared in.
export function serversReducer(s: ServersState, e: ServerInfo): ServersState {
  const i = s.servers.findIndex((x) => x.id === e.id);
  if (i < 0) return { servers: [...s.servers, e] };
  const servers = s.servers.slice();
  servers[i] = e;
  return { servers };
}

// The connection state of the server a root lives on; undefined for a local
// root (nothing to wait for) and for a server not yet heard of.
export function stateOf(root: string, s: ServersState): ConnState | undefined {
  const { host } = parseRoot(root);
  if (host === "local") return undefined;
  return s.servers.find((x) => x.id === host)?.state as ConnState | undefined;
}

export type CanAct = { ok: true } | { ok: false; code: "remote.offline"; params: { server: string; state: string; since: string } };

// Whether an action on `root` can go ahead now (FR-33): local roots always,
// remote ones only while their server is connected. Otherwise the coded
// refusal names the server, its state and the last contact ("" if never).
export function canAct(root: string, s: ServersState): CanAct {
  const { host } = parseRoot(root);
  if (host === "local") return { ok: true };
  const srv = s.servers.find((x) => x.id === host);
  if (srv?.state === "connected") return { ok: true };
  return {
    ok: false,
    code: "remote.offline",
    params: { server: srv ? srv.name || srv.target : host, state: srv?.state ?? "offline", since: srv?.lastContact ?? "" },
  };
}

// Every action site that reaches a root (D23, FR-33) asks the guard before it
// sends anything; a refused action is dropped, never queued.
export type GuardedAction = "save" | "git" | "search" | "quickOpen" | "newTerminal";
export const guardedActions: readonly GuardedAction[] = ["save", "git", "search", "quickOpen", "newTerminal"];

export type Guard =
  | { ok: true }
  | { ok: false; action: GuardedAction; code: "remote.offline"; params: { server: string; state: string; since: string } };

// canAct for a named action: the refusal also says which action it stopped, so
// a notice can name it. Local roots and connected servers pass.
export function remoteGuard(action: GuardedAction, root: string, s: ServersState): Guard {
  const r = canAct(root, s);
  return r.ok ? r : { ...r, action };
}
