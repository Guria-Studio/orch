import type { ServerInfo } from "./servers";

// Where a folder lives: "local" or a server id. A remote root is qualified as
// remote://<id>/<abs path>; a local root is its plain path (docs/arch/
// 002-remote-workspace.md C12, decision D2). Pure.
export type HostId = "local" | string;

const PREFIX = "remote://";

export function parseRoot(root: string): { host: HostId; path: string } {
  if (!root.startsWith(PREFIX)) return { host: "local", path: root };
  const rest = root.slice(PREFIX.length);
  const slash = rest.indexOf("/");
  if (slash < 0) return { host: rest, path: "/" };
  return { host: rest.slice(0, slash), path: rest.slice(slash) };
}

export function qualify(host: HostId, path: string): string {
  return host === "local" ? path : `${PREFIX}${host}${path}`;
}

export function hostOf(root: string): HostId {
  return parseRoot(root).host;
}

// "This Mac" for local (pass the translated `remote.host.local` as `local`),
// the server's display name otherwise; an unknown id reads as itself.
export function hostLabel(host: HostId, servers: readonly ServerInfo[], local = "This Mac"): string {
  if (host === "local") return local;
  return servers.find((s) => s.id === host)?.name || host;
}

// The servers the window knows, for placeText's names where none are passed: a
// message or a row deep in the tree has only the qualified root.
let named: readonly ServerInfo[] = [];
export function nameServers(servers: readonly ServerInfo[]) {
  named = servers;
}

// What a person reads for a qualified root, alone or inside a message: a server
// folder as "server: /path" (remote://<id> is never shown), a local one as is.
export function placeText(text: string, servers: readonly ServerInfo[] = named): string {
  return text.replace(/remote:\/\/([^/\s"'():,]+)(?=\/)/g, (_, id: string) => `${hostLabel(id, servers)}: `);
}

// A server folder this Mac added (desktop.json remoteFolders).
export type RemoteFolder = { server: string; path: string };

export type HostGroup = { host: HostId; label: string; roots: string[] };

// Folder roots grouped by the host they live on, under its label: "This Mac"
// first, then each server in the order its first folder appears. The same
// path on two servers is two entries, since the qualified roots differ. A
// server's folders stay listed whatever its connection state (the offline
// behaviour is F6.8's). Pure.
export function groupByHost(roots: readonly string[], servers: readonly ServerInfo[], local = "This Mac"): HostGroup[] {
  const groups = new Map<HostId, HostGroup>();
  for (const root of roots) {
    const host = hostOf(root);
    const g = groups.get(host) ?? { host, label: hostLabel(host, servers, local), roots: [] };
    if (!g.roots.includes(root)) g.roots.push(root);
    groups.set(host, g);
  }
  return [...groups.values()].sort((a, b) => Number(b.host === "local") - Number(a.host === "local"));
}

// The qualified roots of the saved remote folders.
export function remoteRoots(folders: readonly RemoteFolder[]): string[] {
  return folders.map((f) => qualify(f.server, f.path));
}

// The editor model URI of a file: file:// locally, as FileEditor builds it
// today; orch-remote://<id>/<path> remotely, so two servers never share a model.
export function modelUri(root: string, path: string): string {
  const { host, path: base } = parseRoot(root);
  const abs = `${base.replace(/\/+$/, "")}/${path.replace(/^\/+/, "")}`;
  return host === "local" ? `file://${abs}` : `orch-remote://${host}${abs}`;
}

// The scope's name in quick open and the search panel (FR-25): a remote scope
// reads `devbox: /srv/app`, a local one stays its folder's name as before.
export function scopeLabel(root: string, servers: readonly ServerInfo[]): string {
  const { host, path } = parseRoot(root);
  if (host === "local") return root.split("/").filter(Boolean).pop() ?? root;
  return `${hostLabel(host, servers)}: ${path}`;
}
