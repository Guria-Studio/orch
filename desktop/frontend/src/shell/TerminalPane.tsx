import { useEffect, useRef, useState } from "react";
import { Events } from "@wailsio/runtime";
import { Terminal as XTerm } from "@xterm/xterm";
import { FitAddon } from "@xterm/addon-fit";
import "@xterm/xterm/css/xterm.css";
import { Terminals } from "../../bindings/github.com/Guria-Studio/orch/desktop";
import { t as tr } from "../i18n";
import { refuseOffline, toast, toastError } from "../toasts";
import { pasteData } from "../codeToTerminal";
import { copyOrSay } from "../clipboard";
import { isCopyKey, isSelectAllKey } from "../terminalCopy";
import { installTerminalMouse } from "../terminalMouse";
import { keepSelection } from "../terminalSelection";
import { hasInput, take, watch } from "../terminalInbox";
import { StartupInput } from "../terminalTyped";
import { attach, detach } from "../remoteTerminals";
import type { ServersState } from "../servers";
import { eventParts, inputGate, isRemoteId, offlineNotice, terminalServer, type TermEvent } from "../terminalView";

type TerminalEvent = TermEvent;

const bytes = (b64: string) => Uint8Array.from(atob(b64), (c) => c.charCodeAt(0));

// A chat's code (terminalInbox) is written once the shell is quiet this long
// after its last output, so a new shell has drawn its prompt and turned on
// bracketed paste first; past MAX_WAIT from the view's start it goes anyway.
const QUIET_MS = 150;
const MAX_WAIT_MS = 3000;

// A paste of several lines is refused while the shell starts (terminalTyped.ts):
// until it turns on bracketed paste or, for one that never does (macOS's bash,
// sh), until it is quiet this long after some output, and at most START_MS
// after it opened. Longer than QUIET_MS: a start-up file can print and go on.
const PROMPT_QUIET_MS = 1000;
const START_MS = 10_000;

// A shell in a folder (the Go side's Terminals: a login shell on a pty),
// drawn by xterm.js. It stays mounted while its tab is in the background, so
// the shell keeps running; unmounting (closing the tab) ends it. With agent,
// the pty runs that agent's CLI instead of a shell (Terminals.OpenAgent).
// With remoteId, the shell lives on a server, opened already: the view attaches
// to it from the start. One in the server's home (Terminals.OpenHome, root "")
// only detaches on unmount, leaving the shell running there.
// In a folder on a server, Open and OpenAgent start it there and answer its
// remote id, which the view attaches to; closing the tab ends it, as a local
// one, and so does closing it once reopened on launch (remoteId with that
// folder as root). A remote view (any kind) reads `servers` to know whether
// its server is connected: while it is not, it shows the offline notice and
// sends no keystrokes (FR-20). tabId is its tab's id, where a chat's code
// block posts Send to terminal / Run (terminalInbox, codeToTerminal.ts): that
// input passes the same gate, and is written as pasteData says.
// This module brings xterm.js: Terminal.tsx loads it on demand, and is what
// the window renders. typed is what was typed there before; what is typed here
// before the shell opens joins it (terminalTyped.ts). grabFocus false: the person moved the focus
// elsewhere while this loaded, so it stays there.
export function TerminalPane({
  tabId,
  root,
  agent,
  remoteId,
  active,
  fontSize,
  servers,
  typed: typedBefore,
  grabFocus = true,
}: {
  tabId?: string;
  root: string;
  agent?: string;
  remoteId?: string;
  active: boolean;
  fontSize: number;
  servers?: ServersState;
  typed?: StartupInput;
  grabFocus?: boolean;
}) {
  const [ownTyped] = useState(() => new StartupInput());
  const typed = typedBefore ?? ownTyped;
  const el = useRef<HTMLDivElement>(null);
  const serversRef = useRef(servers);
  serversRef.current = servers;
  const server = terminalServer(root, remoteId);
  // Only a home terminal outlives its tab; a folder's ends with it.
  const home = Boolean(remoteId) && !root;
  const notice = server && servers ? offlineNotice(server, servers) : null;
  const term = useRef<XTerm | null>(null);
  const fit = useRef<FitAddon | null>(null);

  useEffect(() => {
    if (!el.current) return;
    const css = getComputedStyle(document.documentElement);
    const t = new XTerm({
      fontFamily: css.getPropertyValue("--font-mono") || "Menlo, monospace",
      fontSize,
      lineHeight: 1.2,
      cursorBlink: true,
      macOptionIsMeta: true,
      // What installTerminalMouse replays a drag with, to select although the
      // program tracks the mouse.
      macOptionClickForcesSelection: true,
      scrollback: 5000,
      theme: { background: "#0a0a0a", foreground: "#f0f0f0", cursor: "#a78bfa", selectionBackground: "#8b5cf655" },
    });
    const f = new FitAddon();
    t.loadAddon(f);
    // ⌘C copies the selection here (the menu's Copy cannot, terminalCopy.ts)
    // and ⌘A selects the whole terminal; with no selection ⌘C goes on to xterm,
    // which sends nothing for it. preventDefault keeps the menu's item from
    // running after.
    t.attachCustomKeyEventHandler((e) => {
      if (isSelectAllKey(e)) keep.all();
      else if (isCopyKey(e) && t.hasSelection()) void copyOrSay(t.getSelection());
      else return true;
      e.preventDefault();
      return false;
    });
    t.open(el.current);
    const keep = keepSelection(t);
    // A press starts another selection: what was held to the last one is over.
    const forget = (e: MouseEvent) => e.button === 0 && keep.forget();
    el.current.addEventListener("mousedown", forget, true);
    f.fit();
    const mouse = installTerminalMouse(el.current, t);
    term.current = t;
    fit.current = f;

    let id = "";
    let gone = false;
    // What the shell prints before Open answers waits here, so the first
    // prompt is not lost.
    let early: TerminalEvent[] = [];
    const started = Date.now();
    let lastOutput = 0;
    let wait: ReturnType<typeof setTimeout> | undefined;
    // Writes what a chat posted, once the shell is open and quiet.
    const deliver = () => {
      clearTimeout(wait);
      wait = undefined;
      if (!tabId || !id || gone || !hasInput(tabId)) return;
      const now = Date.now();
      const quietFor = lastOutput ? now - lastOutput : 0;
      if (quietFor < QUIET_MS && now - started < MAX_WAIT_MS) {
        wait = setTimeout(deliver, lastOutput ? QUIET_MS - quietFor : QUIET_MS);
        return;
      }
      for (const input of take(tabId)) {
        const g = server && serversRef.current ? inputGate(server, serversRef.current) : null;
        if (g && !g.ok) {
          refuseOffline(g);
          continue;
        }
        const p = pasteData(input.text, { run: input.run, bracketed: Boolean(t.modes?.bracketedPasteMode) });
        if (!p.ok) toast("warning", tr(p.key));
        else void Terminals.Write(id, p.data).catch(() => {});
      }
    };
    const unwatch = tabId ? watch(tabId, deliver) : () => {};
    const show = (e: TerminalEvent) => {
      if (e.data) lastOutput = Date.now();
      for (const p of eventParts(e)) {
        if (p.kind === "data") t.write(bytes(p.data));
        else t.write(`\r\n\x1b[2m${tr(p.key as never, p.params as never)}\x1b[0m\r\n`);
      }
    };
    const off = Events.On("terminal", (ev: { data: TerminalEvent }) => {
      const e = ev.data;
      if (!id) early.push(e);
      else if (e.id === id) show(e);
    });
    // Ends a shell this view opened; one on a server that went away is gone
    // with it, so a failed Close has nothing to say.
    const close = (opened: string) => void Terminals.Close(opened).catch(() => {});
    const send = (d: string) => {
      if (server && serversRef.current && !inputGate(server, serversRef.current).ok) return;
      void Terminals.Write(id, d).catch(() => {});
    };
    const opening = remoteId
      ? attach(remoteId, 0).then(() => remoteId)
      : (agent ? Terminals.OpenAgent(root, agent, t.cols, t.rows) : Terminals.Open(root, t.cols, t.rows)).then((opened) =>
          // A folder on a server: its output comes once attached. A shell
          // opened there that cannot be attached to is ended, not left running.
          isRemoteId(opened) && !gone
            ? attach(opened, 0).then(
                () => opened,
                (err) => {
                  close(opened);
                  throw err;
                },
              )
            : opened,
        );
    opening.then(
      (opened) => {
        if (gone) return home ? void detach(opened).catch(() => {}) : close(opened);
        id = opened;
        early.filter((e) => e.id === id).forEach(show);
        early = [];
        const openedAt = Date.now();
        let ready = false;
        typed.open(send, () => {
          const now = Date.now();
          ready ||= Boolean(t.modes?.bracketedPasteMode) || (lastOutput > 0 && now - lastOutput >= PROMPT_QUIET_MS) || now - openedAt >= START_MS;
          return ready;
        });
        deliver();
      },
      (err) => toastError(err), // a terminal that does not open says why in a toast
    );
    const input = t.onData((d) => typed.key(d));
    // Before xterm sees it: it would hand the lines over as keys, each with its Enter.
    const box = el.current;
    const onPaste = (e: ClipboardEvent) => {
      if (!typed.text(e.clipboardData?.getData("text/plain") ?? "")) return;
      e.preventDefault();
      e.stopPropagation();
    };
    box.addEventListener("paste", onPaste, true);
    const resize = t.onResize(({ cols, rows }) => id && void Terminals.Resize(id, cols, rows).catch(() => {}));
    const ro = new ResizeObserver(() => {
      // A hidden tab has no size to fit to.
      if (el.current?.offsetParent) f.fit();
    });
    ro.observe(el.current);

    return () => {
      gone = true;
      clearTimeout(wait);
      unwatch();
      off();
      ro.disconnect();
      input.dispose();
      typed.close();
      box.removeEventListener("paste", onPaste, true);
      mouse();
      box.removeEventListener("mousedown", forget, true);
      keep.dispose();
      resize.dispose();
      if (id) {
        if (home) void detach(id).catch(() => {});
        else close(id);
      }
      t.dispose();
    };
  }, [root, agent, remoteId, home, tabId, typed]);

  useEffect(() => {
    if (!term.current || term.current.options.fontSize === fontSize) return;
    term.current.options.fontSize = fontSize;
    fit.current?.fit();
  }, [fontSize]);

  const mayFocus = useRef(grabFocus);
  useEffect(() => {
    if (active) {
      fit.current?.fit();
      if (mayFocus.current) term.current?.focus();
    }
    mayFocus.current = true; // from here on, showing the tab focuses it
  }, [active]);

  return (
    <div className="relative size-full">
      {notice && (
        <div role="status" className="absolute inset-x-0 top-0 z-10 bg-amber-950/90 px-3 py-1 text-xs text-amber-200">
          {tr(notice.key as never, notice.params as never)}
        </div>
      )}
      <div ref={el} className="size-full bg-[#0a0a0a] py-1 pl-2" />
    </div>
  );
}
