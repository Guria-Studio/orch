import { useEffect, useRef } from "react";
import { Events } from "@wailsio/runtime";
import { Terminal as XTerm } from "@xterm/xterm";
import { FitAddon } from "@xterm/addon-fit";
import "@xterm/xterm/css/xterm.css";
import { Terminals } from "../../bindings/github.com/Guria-Studio/orch/desktop";
import { t as tr } from "../i18n";
import { errorText } from "../coded";
import { attach, detach } from "../remoteTerminals";

type TerminalEvent = { id: string; data?: string; exit?: boolean };

const bytes = (b64: string) => Uint8Array.from(atob(b64), (c) => c.charCodeAt(0));

// A shell in a folder (the Go side's Terminals: a login shell on a pty),
// drawn by xterm.js. It stays mounted while its tab is in the background, so
// the shell keeps running; unmounting (closing the tab) ends it. With agent,
// the pty runs that agent's CLI instead of a shell (Terminals.OpenAgent).
// With remoteId, the shell lives on a server (opened already, Terminals.OpenHome):
// the view attaches to it from the start and only detaches on unmount, leaving
// the shell running there.
export function TerminalView({ root, agent, remoteId, active, fontSize }: { root: string; agent?: string; remoteId?: string; active: boolean; fontSize: number }) {
  const el = useRef<HTMLDivElement>(null);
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
      scrollback: 5000,
      theme: { background: "#0a0a0a", foreground: "#f0f0f0", cursor: "#a78bfa", selectionBackground: "#8b5cf655" },
    });
    const f = new FitAddon();
    t.loadAddon(f);
    t.open(el.current);
    f.fit();
    term.current = t;
    fit.current = f;

    let id = "";
    let gone = false;
    // What the shell prints before Open answers waits here, so the first
    // prompt is not lost.
    let early: TerminalEvent[] = [];
    const show = (e: TerminalEvent) => {
      if (e.exit) t.write(`\r\n\x1b[2m${tr("shell.terminal.exited")}\x1b[0m\r\n`);
      else if (e.data) t.write(bytes(e.data));
    };
    const off = Events.On("terminal", (ev: { data: TerminalEvent }) => {
      const e = ev.data;
      if (!id) early.push(e);
      else if (e.id === id) show(e);
    });
    const opening = remoteId
      ? attach(remoteId, 0).then(() => remoteId)
      : agent
        ? Terminals.OpenAgent(root, agent, t.cols, t.rows)
        : Terminals.Open(root, t.cols, t.rows);
    opening.then(
      (opened) => {
        if (gone) return void (remoteId ? detach(opened) : Terminals.Close(opened));
        id = opened;
        early.filter((e) => e.id === id).forEach(show);
        early = [];
      },
      (err) => t.write(`\x1b[31m${errorText(err)}\x1b[0m\r\n`),
    );
    const input = t.onData((d) => id && void Terminals.Write(id, d).catch(() => {}));
    const resize = t.onResize(({ cols, rows }) => id && void Terminals.Resize(id, cols, rows).catch(() => {}));
    const ro = new ResizeObserver(() => {
      // A hidden tab has no size to fit to.
      if (el.current?.offsetParent) f.fit();
    });
    ro.observe(el.current);

    return () => {
      gone = true;
      off();
      ro.disconnect();
      input.dispose();
      resize.dispose();
      if (id) void (remoteId ? detach(id) : Terminals.Close(id));
      t.dispose();
    };
  }, [root, agent, remoteId]);

  useEffect(() => {
    if (!term.current || term.current.options.fontSize === fontSize) return;
    term.current.options.fontSize = fontSize;
    fit.current?.fit();
  }, [fontSize]);

  useEffect(() => {
    if (!active) return;
    fit.current?.fit();
    term.current?.focus();
  }, [active]);

  return <div ref={el} className="size-full bg-[#0a0a0a] py-1 pl-2" />;
}
