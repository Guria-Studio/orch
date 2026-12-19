import { useMemo } from "react";
import { hostOf } from "../../hosts";
import type { ServerInfo } from "../../servers";
import { useUsage, type UsageSnapshot, type UsageStore } from "../../usageStore";
import { buildCards, type Card } from "../Usage";
import { cliName, mergeSpend, type Spend } from "../usageSpend";
import { useHostAgents, type HostAgents } from "./agents";
import { useCheckout, type Checkout } from "./checkout";
import { useSessionCount, type SessionCount } from "./sessions";

export type FooterData = { usage: UsageSnapshot; cards: Card[]; agents: HostAgents | null; sessions: SessionCount | null; checkout: Checkout | null; now: number };

// The card of a spend CLI the quota read did not list (as the Usage panel).
const spendCard = (s: Spend): Card => ({ id: s.cli, name: cliName(s.cli), via: "", windows: [], asOf: "", note: "", live: "", paused: null });

// The footer's one reader: every source the items show, read once by StatusBar.
// The measuring row draws the items again from this, without reading again.
// `servers` is for the sources F16 adds (sessions by server state).
export function useFooterData(p: { root: string; servers: readonly ServerInfo[]; off: readonly string[]; refreshKey: number; store?: UsageStore }): FooterData {
  // A switched-off item reads nothing (FR-15): each source runs only while an
  // item that needs it is on. The Usage panel subscribes on its own, so these
  // switches never change what the panel or Settings › Usage show.
  const on = (id: string) => !p.off.includes(id);
  const usage = useUsage(on("quota") || on("spend") || on("agents"), p.store);
  const cards = useMemo(() => mergeSpend(buildCards(usage.local, usage.quotas, usage.readAt || Date.now()), usage.spend, spendCard), [usage]);
  const local = !p.root || hostOf(p.root) === "local";
  const agents = useHostAgents(p.root, on("agents"), p.refreshKey, local ? usage.local : null);
  const host = p.root ? hostOf(p.root) : "local";
  const state = p.servers.find((x) => x.id === host)?.state ?? "offline";
  const sessions = useSessionCount(local ? "" : host, state, !local && on("terminals"), p.refreshKey);
  const checkout = useCheckout(p.root, !local, !!p.root && on("branch"), p.refreshKey);
  return { usage, cards, agents, sessions, checkout, now: usage.readAt || Date.now() };
}
