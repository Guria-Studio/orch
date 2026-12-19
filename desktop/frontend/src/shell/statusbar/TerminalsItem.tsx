import type { FooterActions } from "../StatusBar";

// What the footer's terminals item shows: how many terminals the active
// folder's host has open (this window's tabs for a local folder), and the
// folder they belong to, which the click takes the user to.
export type TerminalsItemData = { count: number; root: string };

// A placeholder for F16.3: draws nothing.
export function TerminalsItem({ item, actions }: { item: TerminalsItemData | null; actions: FooterActions }) {
  void item;
  void actions;
  return null;
}
