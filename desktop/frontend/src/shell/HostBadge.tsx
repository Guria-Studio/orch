import { hostLabel, parseRoot } from "../hosts";
import { useT } from "../i18n";
import { stateOf, type ServersState } from "../servers";

// Where a folder lives: "This Mac" for a local root, else the server's name
// with its connection state (C12 HostBadge). Thin over hosts.ts / servers.ts.
export function HostBadge({ root, servers }: { root: string; servers: ServersState }) {
  const t = useT();
  const { host } = parseRoot(root);
  const label = hostLabel(host, servers.servers, t("remote.host.local"));
  const state = stateOf(root, servers);
  return (
    <span data-host={host} className="inline-flex items-center gap-1 rounded bg-white/5 px-1.5 py-0.5 text-[11px] text-muted-fg">
      <span className="truncate">{label}</span>
      {state && <span className={state === "connected" ? "text-emerald-400" : "text-amber-300"}>{t(`remote.servers.state.${state}`)}</span>}
    </span>
  );
}
