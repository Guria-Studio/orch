import { RefreshCw } from "lucide-react";
import { t } from "../../i18n";

// Re-reads every footer source at once. Busy: disabled, announced, spinning.
export function RefreshButton({ onRefresh, busy }: { onRefresh: () => void; busy: boolean }) {
  return (
    <button
      type="button"
      aria-label={t("statusbar.refresh")}
      aria-busy={busy}
      title={busy ? t("statusbar.refreshing") : t("statusbar.refresh")}
      disabled={busy}
      onClick={onRefresh}
      className="shrink-0 rounded p-0.5 hover:bg-white/[0.06] hover:text-fg disabled:opacity-60"
    >
      <RefreshCw className={`size-3 ${busy ? "animate-spin" : ""}`} aria-hidden />
    </button>
  );
}
