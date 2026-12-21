import { useT } from "../../i18n";
import { hostOf } from "../../hosts";
import { asOfText, terminalsItem, terminalsLabel, terminalsText } from "../../statusBarServer";
import type { FooterActions } from "../StatusBar";
import type { SessionCount } from "./sessions";

// "{count} terminals" for a local folder (the tabs this window has open; the
// click opens that folder's terminal), "{count} sessions" for one on a server
// (every terminal and chat there; the click lists them in Settings › Servers).
// A count the server could not confirm is dimmed and says "as of {time}".
export function TerminalsItem({ root, localTerminals, sessions, actions }: { root: string; localTerminals: number; sessions: SessionCount | null; actions: FooterActions }) {
  useT(); // re-render on a language change
  const item = terminalsItem(root, localTerminals, sessions);
  if (!item) return null;
  const label = terminalsLabel(item);
  const asOf = asOfText(item);
  return (
    <button
      type="button"
      aria-label={label}
      title={label}
      onClick={() => (item.kind === "local" ? actions.openTerminal(root) : actions.openServerSessions(hostOf(root)))}
      className={`shrink-0 rounded px-1 whitespace-nowrap hover:bg-white/[0.06] hover:text-fg ${item.stale ? "opacity-60" : ""}`}
    >
      {terminalsText(item)}
      {asOf && <span> · {asOf}</span>}
    </button>
  );
}
