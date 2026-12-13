import { parseRoot } from "./hosts";

// The servers the page knows, kept by reducing the Go side's "server" events
// (docs/arch/002-remote-workspace.md C12). Pure.

import type { ServerInfo } from "../bindings/github.com/Guria-Studio/orch/desktop/models";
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
