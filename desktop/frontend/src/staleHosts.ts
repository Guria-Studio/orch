import type { ServersState } from "./servers";
import type { HostGroupModel, SidebarModel } from "./sidebarModel";
import type { Overviews } from "./sidebarSnapshot";

// Rows of a host that is away, from the last model seen (FR-19). A server that
// is not connected, or whose snapshot answer is not ok (offline, protocol,
// timeout...), shows the group the last model had for it, stale since the time
// it stopped answering (else the group's own time, else `lastSavedAt`, when
// that model was saved); with no
// such group the live one stays, marked stale. A connected host that answers ok
// is untouched, so reconnecting swaps the saved rows for live ones on the next
// build, and the local group is never stale.
export function withLastKnown(model: SidebarModel, last: SidebarModel | null, overviews: Overviews, servers: ServersState, lastSavedAt?: string): SidebarModel {
  let changed = false;
  const groups = model.groups.map((g): HostGroupModel => {
    if (g.host === "local" || !isAway(g.host, overviews, servers)) return g;
    changed = true;
    const saved = last?.groups.find((x) => x.host === g.host);
    const since = overviews.staleSince.get(g.host) ?? saved?.since ?? lastSavedAt;
    const base = saved ? { ...saved, state: g.state ?? saved.state } : g;
    const out: HostGroupModel = { ...base, stale: true };
    if (since !== undefined) out.since = since;
    else delete out.since;
    return out;
  });
  return changed ? { ...model, groups } : model;
}

/** Whether host is a server that is connected and answered its latest snapshot. */
export function answering(host: string, overviews: Overviews, servers: ServersState): boolean {
  return host !== "local" && overviews.hosts.has(host) && !isAway(host, overviews, servers);
}

function isAway(host: string, overviews: Overviews, servers: ServersState): boolean {
  if (servers.servers.find((s) => s.id === host)?.state !== "connected") return true;
  const h = overviews.hosts.get(host);
  return h !== undefined && !h.ok;
}
