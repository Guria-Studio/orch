import type { FooterActions } from "../StatusBar";

// What the footer's server item shows: for a folder on a server, that server
// and its state; for a local folder, the servers connected out of all. F16.3
// derives it (statusBarServer.ts) and draws it; until then it draws nothing.
export type ServerItemData =
  | { kind: "server"; id: string; name: string; state: "connecting" | "connected" | "reconnecting" | "offline"; reason: string; sessions: number | null; asOf: number | null }
  | { kind: "summary"; connected: number; total: number };

export function ServerItem({ item, actions }: { item: ServerItemData | null; actions: FooterActions }) {
  void item;
  void actions;
  return null;
}
