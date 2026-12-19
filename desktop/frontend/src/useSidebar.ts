import { useEffect, useMemo, useRef, useState } from "react";
import { readLastKnown, saveLastKnown } from "./lastKnown";
import { buildSidebar, type SidebarInput, type SidebarModel } from "./sidebarModel";
import { withLastKnown } from "./staleHosts";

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
export function useSidebar(input: Omit<SidebarInput, "now">): { model: SidebarModel; fromLastKnown: boolean } {
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    const id = setInterval(() => setNow(Date.now()), TICK_MS);
    return () => clearInterval(id);
  }, []);
  const [saved] = useState(() => readLastKnown(storage()));
  const lastKnown = saved?.model ?? null;
  const { workspaces, overviews, conversations, servers, hits, expanded, dismissed, localLabel } = input;
  const model = useMemo(
    () => withLastKnown(buildSidebar({ workspaces, overviews, conversations, servers, hits, expanded, dismissed, localLabel, now }), lastKnown, overviews, servers, saved?.savedAt),
    [workspaces, overviews, conversations, servers, hits, expanded, dismissed, localLabel, now, lastKnown, saved?.savedAt],
  );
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
