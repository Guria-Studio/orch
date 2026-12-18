import { tabKey, type Tab } from "./tabs";
import { inputGate, terminalServer } from "./terminalView";
import type { ServersState } from "./servers";

// A chat code block's way to a terminal (Send to terminal, Run). An agent's
// text is untrusted, so what reaches the shell is decided here, pure:
//
//   - Control characters (< 0x20 but tab and newline, and DEL) are stripped
//     from what is sent, by Send and by Run alike: an ESC could move the
//     cursor, rewrite the screen or close a bracketed paste early. CRLF reads
//     as a newline first, so a Windows-style block is not "suspicious".
//   - Send never writes Enter (\r). When the shell turned on bracketed paste
//     (xterm reports it, ESC[?2004h), the text goes in ESC[200~ … ESC[201~, so
//     a newline in it lands in the line editor instead of running. A shell
//     without it would run each line as it arrives, so Send refuses several
//     lines there.
//   - Run is Send plus Enter. It asks first, showing the command it will
//     write, when the block has more than one non-empty line or had control
//     characters (needsConfirm); the chat asks, this module only says when.

const SHELLS = new Set(["bash", "sh", "zsh", "shell", "console"]);

/** Whether a code block is a shell's: a shell language, or no language at all. */
export function isShell(lang: string | null): boolean {
  return lang === null || SHELLS.has(lang.toLowerCase());
}

/**
 * The commands in a block. A console block (a session: "$ cmd" lines and the
 * output below them) keeps its "$ " lines without the prompt and drops the
 * output; one with no such line, and any other block, is left as written.
 */
export function commandOf(code: string, lang: string | null): string {
  if (lang?.toLowerCase() !== "console") return code;
  const lines = code.split("\n");
  if (!lines.some((l) => l.startsWith("$ "))) return code;
  return lines
    .filter((l) => l.startsWith("$ "))
    .map((l) => l.slice(2))
    .join("\n");
}

// eslint-disable-next-line no-control-regex
const CONTROL = /[\x00-\x08\x0b-\x1f\x7f]/g;
// eslint-disable-next-line no-control-regex
const HAS_CONTROL = /[\x00-\x08\x0b-\x1f\x7f]/;

/** The text with CRLF as LF, control characters (all but tab and newline) and the trailing newline removed; stripped says whether any was there. */
export function sanitize(text: string): { text: string; stripped: boolean } {
  const lf = text.replace(/\r\n/g, "\n");
  return { text: lf.replace(CONTROL, "").replace(/\n+$/, ""), stripped: HAS_CONTROL.test(lf) };
}

/**
 * Whether Run must ask first: a control character (all but tab and newline,
 * CRLF included) always; more than one non-empty line unless lines is false
 * (the person turned that confirmation off in Settings).
 */
export function needsConfirm(text: string, { lines = true }: { lines?: boolean } = {}): boolean {
  if (HAS_CONTROL.test(text)) return true;
  return lines && text.split("\n").filter((l) => l.trim() !== "").length > 1;
}

export type Paste = { ok: true; data: string } | { ok: false; key: "chat.code.send_lines_refused" };

/** The bytes to write to the terminal for text: Send (run false) or Run, in a bracketed paste when the shell turned it on. */
export function pasteData(text: string, { run, bracketed }: { run: boolean; bracketed: boolean }): Paste {
  const body = sanitize(text).text;
  const enter = run ? "\r" : "";
  if (bracketed) return { ok: true, data: `\x1b[200~${body}\x1b[201~${enter}` };
  if (!body.includes("\n")) return { ok: true, data: body + enter };
  if (!run) return { ok: false, key: "chat.code.send_lines_refused" };
  return { ok: true, data: body.replace(/\n/g, "\r") + enter };
}

type TerminalTab = Extract<Tab, { kind: "terminal" }>;

export type Route =
  | { ok: true; tab: TerminalTab; tabId: string }
  | { ok: false; code: "remote.offline"; params: { server: string; state: string; since: string } };

/**
 * The terminal tab a chat's code goes to, for the caller to open (and so
 * activate, in whichever pane holds it: panes.ts): the project's (root)
 * terminal used last (recent, a tab key), else its last one opened, else a new
 * one in the project folder. An agent's terminal runs its CLI, not a shell, and
 * is skipped. A project on a server that is not connected is refused before any
 * tab opens, as its terminal's input would be (inputGate).
 */
export function routeToTerminal(tabs: Tab[], root: string, servers: ServersState, { newId, recent }: { newId: () => string; recent?: string }): Route {
  const shells = tabs.filter((x): x is TerminalTab => x.kind === "terminal" && !x.agent && x.root === root);
  const tab = shells.find((x) => tabKey(x) === recent) ?? shells[shells.length - 1];
  const server = terminalServer(root, tab?.remote);
  if (server) {
    const g = inputGate(server, servers);
    if (!g.ok) return g;
  }
  const target: TerminalTab = tab ?? { kind: "terminal", id: newId(), root };
  return { ok: true, tab: target, tabId: target.id };
}
