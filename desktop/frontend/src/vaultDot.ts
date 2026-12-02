// The sidebar's "Onboard NSD" link: the colour of its status dot, its
// tooltip, and whether a click goes to Settings instead of the graph tab.
// Read from Vault.Status (no request to the site): `reachable` is what the
// last check said, null until something asked.
import type { VaultStatus } from "../bindings/github.com/Guria-Studio/orch/desktop/models";
import { t } from "./i18n";
import { vaultReason } from "./vault";

export type VaultDotState = "ok" | "failing" | "off";
export type VaultDot = { state: VaultDotState; title: string; opensSettings: boolean };

// The title is said in the current language, and the last check's reason by
// its code (desktop/vault.go) when it has one.
export function vaultDot(s: (Pick<VaultStatus, "configured" | "reachable" | "error"> & Partial<Pick<VaultStatus, "errorCode" | "errorParams">>) | null): VaultDot {
  // Not known yet: no dot colour, and the graph tab (it has its own Connect).
  if (!s) return { state: "off", title: t("vault.dot.unknown"), opensSettings: false };
  if (!s.configured) {
    return { state: "off", title: t("vault.dot.unconfigured"), opensSettings: true };
  }
  if (s.reachable === false) {
    const why = s.error.trim() ? vaultReason(s.errorCode, s.errorParams, s.error.trim()) : "";
    return { state: "failing", title: why ? t("vault.dot.failed_why", { why }) : t("vault.dot.failed"), opensSettings: false };
  }
  if (s.reachable === null) return { state: "ok", title: t("vault.dot.unchecked"), opensSettings: false };
  return { state: "ok", title: t("vault.dot.connected"), opensSettings: false };
}
