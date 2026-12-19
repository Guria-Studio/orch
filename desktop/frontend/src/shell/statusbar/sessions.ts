// What the footer's server item says about the sessions on a server: how many
// there are, and when that was read ("as of"). F16.3 fills it; until then it
// knows nothing, and the items draw nothing from it.
export type SessionCount = { count: number; asOf: number };

// `state` is the server's (connecting, connected, reconnecting, offline): only
// a connected one can be asked.
export function useSessionCount(serverId: string, state: string, enabled: boolean, refreshKey: number): SessionCount | null {
  void serverId;
  void state;
  void enabled;
  void refreshKey;
  return null;
}
