import { ResponsiveContainer } from "recharts";
import { useT } from "../../i18n";
import type { BodyProps } from "./bodies";

// The Spend component (PRD FR-18, FR-19), drawn with Recharts in the lazy
// chunk only (D7). Filled by F10.3.T2.
export function SpendChart(_: BodyProps) {
  const t = useT();
  return (
    <ResponsiveContainer width="100%" height={0}>
      <div className="text-xs text-muted-fg">{t("show.heading.spend")}</div>
    </ResponsiveContainer>
  );
}
