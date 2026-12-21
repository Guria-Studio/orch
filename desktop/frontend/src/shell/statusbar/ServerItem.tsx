import { useT } from "../../i18n";
import { hostTone } from "../../servers";
import type { ServerInfo } from "../../servers";
import { serverItem, serverLabel, serverText } from "../../statusBarServer";
import type { FooterActions } from "../StatusBar";

const DOT = { online: "bg-green-500", connecting: "bg-yellow-500", offline: "bg-red-500" } as const;

// The server the active folder lives on and its state ("devbox reconnecting"),
// or for a local folder the servers connected out of all ("2/3 servers"); it
// follows the servers reducer live. Nothing when no server is configured. The
// offline reason is the tooltip; the click opens Settings › Servers.
export function ServerItem({ root, servers, actions }: { root: string; servers: readonly ServerInfo[]; actions: FooterActions }) {
  useT(); // re-render on a language change
  const item = serverItem(root, servers);
  if (!item) return null;
  const label = serverLabel(item);
  const tone = item.kind === "remote" ? hostTone(item.state) : item.connected === item.total ? "online" : item.connected === 0 ? "offline" : "connecting";
  return (
    <button
      type="button"
      aria-label={label}
      title={item.kind === "remote" && item.reason ? item.reason : label}
      onClick={() => actions.openSettings("servers")}
      className="flex shrink-0 items-center gap-1.5 rounded px-1 whitespace-nowrap hover:bg-white/[0.06] hover:text-fg"
    >
      <span aria-hidden className={`size-1.5 rounded-full ${DOT[tone]}`} />
      {serverText(item)}
    </button>
  );
}
