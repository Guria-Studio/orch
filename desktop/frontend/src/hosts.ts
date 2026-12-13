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

// The editor model URI of a file: file:// locally, as FileEditor builds it
// today; orch-remote://<id>/<path> remotely, so two servers never share a model.
export function modelUri(root: string, path: string): string {
  const { host, path: base } = parseRoot(root);
  const abs = `${base.replace(/\/+$/, "")}/${path.replace(/^\/+/, "")}`;
  return host === "local" ? `file://${abs}` : `orch-remote://${host}${abs}`;
}
