import { pasteData } from "./codeToTerminal";
import { t } from "./i18n";
import { toast } from "./toasts";

// What xterm answers a program that asks (cursor position, colours, focus), or
// tells it of the mouse: it comes with the keys, and is not typing.
// eslint-disable-next-line no-control-regex
const REPORT = /^\x1b(\[[?>]?[\d;]*[cRnty]|\[\?[\d;]*\$y|\[[IO]$|\[<[\d;]+[Mm]|\]\d|P[\d>!$+|])/;
// Enter, ⌃J, ⌃C and ⌃U: what follows is another line.
// eslint-disable-next-line no-control-regex
const LINE_END = /[\r\n\x03\x15]$/;
const KILL_LINE = "\x15"; // ⌃U, to a line editor and to a bare tty alike

/**
 * What is typed and pasted in a terminal while its shell starts: from before
 * xterm.js has loaded until the shell is ready (TerminalPane says when).
 *
 * Until then no shell has bracketed paste on, and several lines would run one
 * by one as they arrive, so a paste of them is refused, with all that is typed
 * until the shell is ready. A command is dropped whole: the line it was pasted
 * in, and one begun before the shell was ready, to its Enter.
 */
export class StartupInput {
  private kept = ""; // for the shell, before it is open
  private write: ((data: string) => void) | null = null;
  private ready = () => false;
  private dropping = false;
  private partial = false; // a line was begun, sent or dropped, and has no Enter yet

  /** The shell is open: what was kept goes to it. */
  open(write: (data: string) => void, ready: () => boolean) {
    this.write = write;
    this.ready = ready;
    if (this.kept) write(this.kept);
    this.kept = "";
  }

  /** The shell, or its view, is gone. */
  close() {
    this.write = null;
    this.ready = () => false;
  }

  /** Forgets what was kept or refused. */
  clear() {
    this.kept = "";
    this.dropping = this.partial = false;
  }

  /** Takes the bytes of a key, or what xterm sends. */
  key(data: string) {
    if (!data) return;
    if (REPORT.test(data)) return this.write?.(data);
    const ready = this.ready();
    if (this.dropping && ready && !this.partial) this.dropping = false;
    this.partial = !LINE_END.test(data);
    if (!this.dropping) return this.send(data);
    if (ready && !this.partial) {
      this.dropping = false;
      say(); // the line just ended did not run: nothing else tells
    }
  }

  /** Takes a paste, or text typed in the box before xterm; false leaves it to xterm, once the shell is ready. */
  text(text: string): boolean {
    const ready = this.ready();
    if (ready && !(this.dropping && this.partial)) {
      this.dropping = false;
      return false;
    }
    const p = pasteData(text.replace(/\r\n?/g, "\n"), { run: false, bracketed: false });
    if (p.ok && !ready) {
      if (!p.data) return true;
      this.partial = true;
      if (!this.dropping) this.send(p.data);
      return true;
    }
    // Several lines; or a paste into a line that is being dropped, which ends it.
    if (!this.dropping && this.partial && this.write) this.write(KILL_LINE);
    this.kept = "";
    this.partial = false;
    this.dropping = !ready;
    say();
    return true;
  }

  private send(data: string) {
    if (this.write) this.write(data);
    else this.kept += data;
  }
}

const say = () => toast("warning", t("shell.terminal.paste_refused"));
