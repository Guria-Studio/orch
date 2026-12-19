import type { Layout } from "../../paneTree";
import type { Zone } from "../../paneZones";

// The layer over the whole middle while a tab is dragged (arch 007 C18, D17):
// it hit-tests the panes' rects, draws the preview and on drop reports the pane
// and the zone. Stub: F20.2 fills it; until then the strips' own drop moves a tab.
export function PaneDropLayer(_props: { layout: Layout; draggingTab: string | null; onDropTab: (leaf: string, zone: Zone) => void }) {
  return null;
}
