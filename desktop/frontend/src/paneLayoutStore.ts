// The panes' shape remembered across launches (arch 007 C19, D18): saved to
// localStorage "orch.layout" with the server terminals in it, loaded on launch,
// and the leaves waiting for their server terminals held as pending.
// Stub: F20.4 fills it; until then the window starts with one pane.
import type { Dispatch, SetStateAction } from "react";
import { EMPTY, open, type Layout } from "./paneTree";
import type { ServersState } from "./servers";
import type { RemoteTab } from "./models";
import type { Tab } from "./tabs";

/** The layout the window starts from. */
export function initialLayout(_store?: Storage): Layout {
  return EMPTY;
}

export type LayoutMemory = {
  /** Leaf id → the name of the server whose terminals it waits for ("Waiting for <server>"). */
  pending: Record<string, string>;
  /** Where a restored server terminal goes: its saved pane, else where a tab opens. */
  place(l: Layout, t: Tab): Layout;
};

const NONE: LayoutMemory = { pending: {}, place: open };

export function useLayoutMemory(_layout: Layout, _setLayout: Dispatch<SetStateAction<Layout>>, _ctx: { savedRemote: RemoteTab[]; servers: ServersState }): LayoutMemory {
  return NONE;
}
