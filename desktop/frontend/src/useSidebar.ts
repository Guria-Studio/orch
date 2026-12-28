import { useEffect, useMemo, useRef, useState } from "react";
import { readLastKnown, saveLastKnown } from "./lastKnown";
import { buildSidebar, type HostGroupModel, type SidebarInput, type SidebarModel } from "./sidebarModel";
import { answering, withLastKnown } from "./staleHosts";

const TICK_MS = 60_000;
export const SAVE_EVERY_MS = 10_000;

function storage(): Storage | null {
  try {
    return typeof window === "undefined" ? null : window.localStorage;
  } catch {
    return null;
  }
}

// The model the tree renders: buildSidebar memoised, with `now` from a clock
// that ticks once a minute (so idle and relative times move). Until a build has
// loaded projects it returns the last-known model saved by an earlier run
// (fromLastKnown), and it saves each fresh build at most every SAVE_EVERY_MS.
// An away server shows its last rows of this session; the saved ones stand in
// only for a server that has not answered since the window opened.
export function useSidebar(input: Omit<SidebarInput, "now">): { model: SidebarModel; fromLastKnown: boolean } {
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    const id = setInterval(() => setNow(Date.now()), TICK_MS);
    return () => clearInterval(id);
  }, []);
  const [saved] = useState(() => readLastKnown(storage()));
  const lastKnown = saved?.model ?? null;
  const { workspaces, overviews, conversations, servers, hits, expanded, dismissed, localLabel } = input;
  const session = useRef(new Map<string, HostGroupModel>()); // by server, since when it was so
  const model = useMemo(() => {
    const built = buildSidebar({ workspaces, overviews, conversations, servers, hits, expanded, dismissed, localLabel, now });
    const groups = new Map((lastKnown?.groups ?? []).map((g) => [g.host, g]));
    for (const [host, g] of session.current) groups.set(host, g);
    const out = withLastKnown(built, { groups: [...groups.values()] }, overviews, servers, saved?.savedAt);
    for (const g of built.groups) {
      if (answering(g.host, overviews, servers)) session.current.set(g.host, { ...g, since: new Date(Date.now()).toISOString() });
    }
    return out;
  }, [workspaces, overviews, conversations, servers, hits, expanded, dismissed, localLabel, now, lastKnown, saved?.savedAt]);
  const loaded = useRef(false);
  if (workspaces.length > 0) loaded.current = true;
  const showLast = lastKnown !== null && !loaded.current;

  const savedAt = useRef<number | null>(null);
  useEffect(() => {
    if (!loaded.current) return;
    const t = Date.now();
    if (savedAt.current !== null && t - savedAt.current < SAVE_EVERY_MS) return;
    savedAt.current = t;
    saveLastKnown(storage(), model, t);
  }, [model]);

  return showLast ? { model: withLastKnown(lastKnown, lastKnown, overviews, servers, saved?.savedAt), fromLastKnown: true } : { model, fromLastKnown: false };
}
