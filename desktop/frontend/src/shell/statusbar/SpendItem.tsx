import type { UsageSnapshot } from "../../usageStore";
import type { FooterActions } from "../StatusBar";

// What the footer says about spend: today's and this week's against the
// budget. A placeholder for F16.2: draws nothing.
export function SpendItem({ spend, actions }: { spend: UsageSnapshot["spend"]; actions: FooterActions }) {
  void spend;
  void actions;
  return null;
}
