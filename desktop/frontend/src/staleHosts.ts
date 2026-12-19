import type { ServersState } from "./servers";
import type { SidebarModel } from "./sidebarModel";
import type { Overviews } from "./sidebarSnapshot";

// Rows of a host that is away, from the last model seen (FR-19). Stub (F14.1):
// the model as it is; F14.5 fills it.
export function withLastKnown(model: SidebarModel, _last: SidebarModel | null, _overviews: Overviews, _servers: ServersState): SidebarModel {
  return model;
}
