import type { ServersState } from "./servers";
import type { RemoteTab } from "./models";

// Which remote terminal and chat tabs to reopen on launch (D21), from
// Servers.Tabs() and the servers the page knows. Pure.

export type RestoredTab = {
  kind: "terminal" | "chat";
  server: string;
  session: string;
  /** The tab's id, "<server>:<session>", as Terminals.Attach takes it. */
  id: string;
  title: string;
  /** The server folder a terminal was opened in (its qualified root), "" for a home terminal or a chat. */
  root: string;
  /** Always 0: the backlog is replayed in full into a fresh view. */
  from: 0;
  /** Whether the server is connected now; if not, attach once it is. */
  ready: boolean;
};

export function restoreTabs(saved: RemoteTab[], s: ServersState): RestoredTab[] {
  const seen = new Set<string>();
  const out: RestoredTab[] = [];
  for (const t of saved) {
    if (t.kind !== "terminal" && t.kind !== "chat") continue;
    const srv = s.servers.find((x) => x.id === t.server);
    if (!srv) continue; // the server was removed
    const id = `${t.server}:${t.session}`;
    const key = `${t.kind}:${id}`;
    if (seen.has(key)) continue;
    seen.add(key);
    out.push({ kind: t.kind, server: t.server, session: t.session, id, title: t.title, root: t.root ?? "", from: 0, ready: srv.state === "connected" });
  }
  return out;
}
