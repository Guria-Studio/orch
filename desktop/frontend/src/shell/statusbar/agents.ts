import { useCallback, useEffect, useMemo, useState } from "react";
import { ChatService } from "../../../bindings/github.com/Guria-Studio/orch/desktop";
import type { CLIUsage } from "../../models";
import { agentsFound, agentsFoundRemote, type HostAgents } from "../../statusBarAgents";

export type { HostAgents } from "../../statusBarAgents";

// What the footer's agents item reads: the agent CLIs the active folder's host
// has. `local` is the usage snapshot's CLIs for a local folder (or none), null
// for one on a server. A local answer is derived, with no call. A server's is
// asked (ChatService.ConnectedAgents) when the folder becomes active, when
// `refreshKey` changes and when the window gets focus; a call that fails keeps
// the last answer and says nothing (NFR-7: the footer never toasts).
export function useHostAgents(root: string, enabled: boolean, refreshKey: number, local: CLIUsage[] | null): HostAgents | null {
  const fromLocal = useMemo(() => (local ? agentsFound(local) : null), [local]);
  const remote = local === null && root !== "";
  const [last, setLast] = useState<{ root: string; agents: HostAgents } | null>(null);
  const ask = useCallback(
    (live: () => boolean) => {
      ChatService.ConnectedAgents(root).then(
        (list) => live() && setLast({ root, agents: agentsFoundRemote(list ?? []) }),
        () => {},
      );
    },
    [root],
  );
  useEffect(() => {
    if (!enabled || !remote) return;
    let alive = true;
    const live = () => alive;
    ask(live);
    const onFocus = () => ask(live);
    window.addEventListener("focus", onFocus);
    return () => {
      alive = false;
      window.removeEventListener("focus", onFocus);
    };
  }, [enabled, remote, ask, refreshKey]);
  if (!enabled) return null;
  if (!remote) return fromLocal;
  // A previous folder's answer is not this one's.
  return last && last.root === root ? last.agents : null;
}
