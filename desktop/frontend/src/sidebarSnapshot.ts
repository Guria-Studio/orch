import { useEffect, useRef, useState } from "react";
import { Sidebar } from "../bindings/github.com/Guria-Studio/orch/desktop";
import type { HostState, SidebarSnapshot } from "../bindings/github.com/Guria-Studio/orch/desktop/models";
import type { FolderOverview } from "./models";
import { hostOf } from "./hosts";

// The app's poll period (src/api.ts), docs/arch/005-orca-style-sidebar.md C5.
export const SNAPSHOT_PERIOD_MS = 10_000;

export type Overviews = {
  byRoot: Map<string, FolderOverview>; // project / folder root -> overview
  hosts: Map<string, HostState>;
  staleSince: Map<string, string>; // host -> ISO time it stopped answering
};

export const emptyOverviews = (): Overviews => ({ byRoot: new Map(), hosts: new Map(), staleSince: new Map() });

// Folds a snapshot into what the page holds. A host that answered replaces its
// entries (a root it no longer returns is dropped) and is no longer stale; a
// host that did not keeps the entries it had and is stale since the first
// time it stopped answering. Pure: `prev` is never mutated.
export function mergeSnapshot(prev: Overviews, next: SidebarSnapshot): Overviews {
  const hosts = new Map(prev.hosts);
  const staleSince = new Map(prev.staleSince);
  const okHosts = new Set<string>();
  for (const h of next.hosts ?? []) {
    hosts.set(h.host, h);
    if (h.ok) {
      okHosts.add(h.host);
      staleSince.delete(h.host);
    } else if (!staleSince.has(h.host)) {
      staleSince.set(h.host, next.at);
    }
  }
  const byRoot = new Map<string, FolderOverview>();
  for (const [root, o] of prev.byRoot) if (!okHosts.has(hostOf(root))) byRoot.set(root, o);
  for (const o of next.folders ?? []) if (okHosts.has(hostOf(o.root))) byRoot.set(o.root, o);
  return { byRoot, hosts, staleSince };
}

// Reads Sidebar.Snapshot once when enabled, every SNAPSHOT_PERIOD_MS, on window
// focus and when connectedKey changes; the latest call wins. Nothing is called
// while disabled.
export function useSidebarSnapshot(roots: string[], o: { enabled: boolean; connectedKey: string }): Overviews {
  const [overviews, setOverviews] = useState<Overviews>(emptyOverviews);
  const seq = useRef(0);
  const rootsRef = useRef(roots);
  rootsRef.current = roots;
  const { enabled, connectedKey } = o;
  useEffect(() => {
    if (!enabled) return;
    const read = () => {
      const mine = ++seq.current;
      Sidebar.Snapshot(rootsRef.current).then(
        (snap) => {
          if (mine === seq.current && snap) setOverviews((prev) => mergeSnapshot(prev, snap));
        },
        () => {}, // a failed call keeps what the page has; the next tick retries
      );
    };
    read();
    const timer = setInterval(read, SNAPSHOT_PERIOD_MS);
    window.addEventListener("focus", read);
    return () => {
      clearInterval(timer);
      window.removeEventListener("focus", read);
      seq.current++;
    };
  }, [enabled, connectedKey]);
  return overviews;
}
