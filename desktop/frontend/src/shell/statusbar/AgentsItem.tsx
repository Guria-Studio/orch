import type { FooterActions } from "../StatusBar";
import type { HostAgents } from "./agents";

// The agent CLIs the folder's host has. A placeholder for F15.3: draws nothing.
export function AgentsItem({ agents, actions }: { agents: HostAgents | null; actions: FooterActions }) {
  void agents;
  void actions;
  return null;
}
