// The sidebar's "Onboard NSD" link: the colour of its status dot, its
// tooltip, and whether a click goes to Settings instead of the graph tab.
// Read from Vault.Status (no request to the site): `reachable` is what the
// last check said, null until something asked.
import type { VaultStatus } from "../bindings/github.com/Guria-Studio/orch/desktop/models";

export type VaultDotState = "ok" | "failing" | "off";
export type VaultDot = { state: VaultDotState; title: string; opensSettings: boolean };

export function vaultDot(s: Pick<VaultStatus, "configured" | "reachable" | "error"> | null): VaultDot {
  // Not known yet: no dot colour, and the graph tab (it has its own Connect).
  if (!s) return { state: "off", title: "Onboard NSD vault", opensSettings: false };
  if (!s.configured) {
    return { state: "off", title: "NSD vault not configured: click to set it up in Settings", opensSettings: true };
  }
  if (s.reachable === false) {
    const why = s.error.trim();
    return { state: "failing", title: why ? `NSD vault: last check failed: ${why}` : "NSD vault: last check failed", opensSettings: false };
  }
  if (s.reachable === null) return { state: "ok", title: "NSD vault configured (not checked yet)", opensSettings: false };
  return { state: "ok", title: "NSD vault connected", opensSettings: false };
}
