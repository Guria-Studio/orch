import { useT } from "../../i18n";
import type { BodyProps } from "./bodies";

// The Estimate component (PRD FR-15..FR-17). Filled by F10.2.T2.
export function EstimateCard(_: BodyProps) {
  const t = useT();
  return <div className="text-xs text-muted-fg">{t("show.heading.estimate")}</div>;
}
