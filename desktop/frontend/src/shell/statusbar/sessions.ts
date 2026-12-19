import { useEffect, useState } from "react";
import { Servers } from "../../../bindings/github.com/Guria-Studio/orch/desktop";
import type { Session } from "../../../bindings/github.com/Guria-Studio/orch/internal/workspace/models";

// What the footer's server item says about the sessions on a server: how many
// there are (terminals and chats alike, D4) with the split for the tooltip,
// and when that was read ("as of"). `stale` marks a count the server could not
// confirm: it is not connected now, or the last read failed.
export type SessionCount = { count: number; terminals: number; chats: number; asOf: number; stale: boolean };

export const SESSIONS_POLL_MS = 60_000;

export function countSessions(list: readonly Session[] | null | undefined, asOf: number): SessionCount {
  const all = list ?? [];
  const chats = all.filter((s) => s.Kind === "chat").length;
  return { count: all.length, terminals: all.filter((s) => s.Kind === "terminal").length, chats, asOf, stale: false };
}

// `state` is the server's (connecting, connected, reconnecting, offline): only
// a connected one is asked (D5). It is read when the folder becomes active, on
// each change of that server's state, on `refreshKey` and every 60 s; while the
// server is not connected nothing is called and the last count comes back
// stale. `enabled` false (a local folder, the item switched off) reads nothing.
export function useSessionCount(serverId: string, state: string, enabled: boolean, refreshKey: number): SessionCount | null {
  const [last, setLast] = useState<{ server: string; value: SessionCount } | null>(null);
  const [tick, setTick] = useState(0);
  const active = enabled && serverId !== "" && state === "connected";

  useEffect(() => {
    if (!active) return;
    const id = setInterval(() => setTick((n) => n + 1), SESSIONS_POLL_MS);
    return () => clearInterval(id);
  }, [active, serverId]);

  useEffect(() => {
    if (!active) return;
    let live = true;
    // The call sits inside the promise chain so a throw (a binding missing, the
    // window closing) is a failed read like any other.
    Promise.resolve()
      .then(() => Servers.Sessions(serverId))
      .then(
        (list) => live && setLast({ server: serverId, value: countSessions(list, Date.now()) }),
        () => live && setLast((l) => (l && l.server === serverId ? { server: serverId, value: { ...l.value, stale: true } } : l)),
      );
    return () => {
      live = false;
    };
  }, [active, serverId, state, refreshKey, tick]);

  if (!enabled || serverId === "" || !last || last.server !== serverId) return null;
  return active ? last.value : { ...last.value, stale: true };
}
