import { fromCode, getLocale, t, type Vars } from "./i18n";
import { parseRoot } from "./hosts";
import type { ServerInfo } from "./servers";

// What the footer's server and terminals items say (docs/arch/006-status-bar.md,
// Interfaces). Pure: the components draw what these return.

export type ConnState = "connecting" | "connected" | "reconnecting" | "offline";

export type ServerItem =
  | { kind: "remote"; id: string; name: string; state: ConnState; reason: string }
  | { kind: "local"; connected: number; total: number };

const STATES: readonly ConnState[] = ["connecting", "connected", "reconnecting", "offline"];
const stateOf = (s: string | undefined): ConnState => (STATES.includes(s as ConnState) ? (s as ConnState) : "offline");

// The reason an offline server gives, in the user's language when the Go side
// sent a code the dictionary knows, else its own text.
function reasonOf(s: ServerInfo): string {
  const params: Vars = {};
  for (const [k, v] of Object.entries(s.params ?? {})) if (v !== undefined) params[k] = v;
  return fromCode(s.errorCode, s.error ?? "", params);
}

// null: no server configured, so there is nothing to say. For a folder on a
// server, that server and its state (a server this window has not heard of
// reads as offline); for a local folder, the servers connected out of all.
export function serverItem(activeRoot: string, servers: readonly ServerInfo[]): ServerItem | null {
  if (servers.length === 0) return null;
  const { host } = parseRoot(activeRoot);
  if (host === "local") return { kind: "local", connected: servers.filter((s) => s.state === "connected").length, total: servers.length };
  const s = servers.find((x) => x.id === host);
  const state = stateOf(s?.state);
  return { kind: "remote", id: host, name: s ? s.name || s.target : host, state, reason: s && state === "offline" ? reasonOf(s) : "" };
}

const stateWord = (state: ConnState) => t(`statusbar.server.${state}`);

// What the item shows: "devbox reconnecting", "2/3 servers".
export function serverText(i: ServerItem): string {
  return i.kind === "remote" ? `${i.name} ${stateWord(i.state)}` : t("statusbar.server.summary", { connected: i.connected, total: i.total });
}

// The accessible name, also the tooltip when there is no reason to give.
export function serverLabel(i: ServerItem): string {
  if (i.kind === "local") return t("statusbar.server.label_summary", { connected: i.connected, total: i.total });
  const state = stateWord(i.state);
  return i.reason ? t("statusbar.server.label_reason", { name: i.name, state, reason: i.reason }) : t("statusbar.server.label", { name: i.name, state });
}

// A count of sessions on a server and when it was read, as the hook keeps it.
export type SessionsRead = { count: number; asOf: number; stale: boolean };

export type TerminalsItem = { kind: "local" | "remote"; count: number; asOf: number | null; stale: boolean };

// The terminals this window has open for a local folder (counted from its
// tabs), or every session (terminal and chat) of the server a remote folder
// lives on. null: a remote folder whose server has not been read yet.
export function terminalsItem(root: string, localTerminals: number, sessions: SessionsRead | null): TerminalsItem | null {
  if (parseRoot(root).host === "local") return { kind: "local", count: localTerminals, asOf: null, stale: false };
  return sessions ? { kind: "remote", count: sessions.count, asOf: sessions.asOf, stale: sessions.stale } : null;
}

const clock = (ms: number) => new Date(ms).toLocaleTimeString(getLocale(), { hour: "2-digit", minute: "2-digit" });

// "2 terminals", "3 sessions"; a stale count says when it was true.
export function terminalsText(i: TerminalsItem): string {
  return t(i.kind === "local" ? "statusbar.terminals" : "statusbar.sessions", { count: i.count });
}

export const asOfText = (i: TerminalsItem): string => (i.stale && i.asOf !== null ? t("statusbar.as_of", { time: clock(i.asOf) }) : "");

// The accessible name, also the tooltip: the text, then "as of {time}" if stale.
export function terminalsLabel(i: TerminalsItem): string {
  const asOf = asOfText(i);
  return asOf ? `${terminalsText(i)}, ${asOf}` : terminalsText(i);
}
