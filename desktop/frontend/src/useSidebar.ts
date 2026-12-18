import { useEffect, useMemo, useState } from "react";
import { buildSidebar, type SidebarInput, type SidebarModel } from "./sidebarModel";

const TICK_MS = 60_000;

// The model the tree renders: buildSidebar memoised, with `now` from a clock
// that ticks once a minute (so idle and relative times move). F13.4 adds the
// last-known start and its saving.
export function useSidebar(input: Omit<SidebarInput, "now">): { model: SidebarModel; fromLastKnown: boolean } {
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    const id = setInterval(() => setNow(Date.now()), TICK_MS);
    return () => clearInterval(id);
  }, []);
  const { workspaces, overviews, conversations, servers, hits, expanded, dismissed, localLabel } = input;
  const model = useMemo(
    () => buildSidebar({ workspaces, overviews, conversations, servers, hits, expanded, dismissed, localLabel, now }),
    [workspaces, overviews, conversations, servers, hits, expanded, dismissed, localLabel, now],
  );
  return { model, fromLastKnown: false };
}
