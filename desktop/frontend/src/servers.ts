import { parseRoot } from "./hosts";

// The servers the page knows, kept by reducing the Go side's "server" events
// (docs/arch/002-remote-workspace.md C12). Pure.

// LOCAL STAND-INS for the bindings of desktop/servers.go (F5.1.T7), with the
// field names of the arch's Go structs. When T7's bindings are generated, replace
// this block with
//   import type { ServerInfo, UpgradeAsk, Notice } from "../bindings/github.com/Guria-Studio/orch/desktop/models";
// and keep `ConnState` below.
export type ConnState = "connecting" | "connected" | "reconnecting" | "offline";
export type ConnStep = "dialing" | "authenticating" | "approving" | "probing" | "installing" | "starting" | "attaching";
export type Notice = { Code: string; Params?: Record<string, string> };
export type Session = { ID: string; Kind: string; Title: string; Dir: string; Started: string };
export type UpgradeAsk = { From: string; Sessions: Session[] };
export type ServerInfo = {
  id: string;
  target: string;
  name: string;
  state: ConnState;
  step?: ConnStep;
  progress?: number;
  url?: string;
  lastContact?: string;
  os?: string;
  arch?: string;
  home?: string;
  error?: string;
  errorCode?: string;
  params?: Record<string, string>;
  upgrade?: UpgradeAsk;
  notices?: Notice[];
};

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
  return s.servers.find((x) => x.id === host)?.state;
}
