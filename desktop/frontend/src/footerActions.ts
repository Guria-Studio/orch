import { tabKey, type Tab } from "./tabs";

type TerminalTab = Extract<Tab, { kind: "terminal" }>;

/**
 * The terminal tab the footer's terminals item takes the user to (D10): the
 * folder's last-used one (lastTerminal[root], a tab key) while it is still
 * open, else a new terminal tab in the folder. Another folder's terminals,
 * a server's own sessions (remote) and an agent's CLI are never the target.
 * App opens the result, which shows it in whichever pane holds it.
 */
export function terminalTarget(tabs: readonly Tab[], lastTerminal: Readonly<Record<string, string>>, root: string, newId: () => string = () => crypto.randomUUID()): TerminalTab {
  const recent = lastTerminal[root];
  const shell = (x: Tab): x is TerminalTab => x.kind === "terminal" && !x.agent && !x.remote && x.root === root;
  return tabs.find((x): x is TerminalTab => shell(x) && tabKey(x) === recent) ?? { kind: "terminal", id: newId(), root };
}
