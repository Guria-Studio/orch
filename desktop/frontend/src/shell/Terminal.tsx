import { useEffect, useLayoutEffect, useRef, useState, type ComponentProps } from "react";
import { flushSync } from "react-dom";
import { Terminals } from "../../bindings/github.com/Guria-Studio/orch/desktop";
import { onceLoader } from "../chunkLoad";
import { errorText } from "../coded";
import { useT } from "../i18n";
import { take } from "../terminalInbox";
import { keyData } from "../terminalKeys";
import { StartupInput } from "../terminalTyped";

type PaneView = (typeof import("./TerminalPane"))["TerminalPane"];

// A terminal tab. The view itself (TerminalPane.tsx) brings xterm.js and is a
// chunk of its own, off the main entry (scripts/chunk-budget.mjs), loaded once
// startup has settled (prefetchTerminal, from App) or by the first terminal.
// The shell opens when the view mounts, with xterm there to measure its size
// and draw its first output.
let loaded: PaneView | null = null;
const load = onceLoader(() => import("./TerminalPane").then((m) => (loaded = m.TerminalPane)));

/** Loads the terminal's chunk ahead of need; a failure shows when a terminal opens. */
export function prefetchTerminal() {
  load().catch(() => {});
}

// A load quicker than this shows only the terminal's background.
const SLOW_MS = 200;
// After a composition, the keydown that ended it is still to come (WebKit): the
// swap waits this long, so that xterm does not get it.
const COMPOSED_MS = 50;

type Props = Omit<ComponentProps<PaneView>, "typed" | "grabFocus">;

export function TerminalView(props: Props) {
  const { tabId, root, remoteId, active } = props;
  const t = useT();
  // Not lazy() with Suspense: React holds a fallback it has shown for some
  // 300 ms, and this way a loaded chunk draws at once.
  const [Pane, setPane] = useState(() => loaded);
  const [error, setError] = useState("");
  const [slow, setSlow] = useState(false);
  const box = useRef<HTMLTextAreaElement>(null);
  const [typed] = useState(() => new StartupInput()); // what is typed before the shell opens, sent once it does
  const composing = useRef(false);
  const swap = useRef<(() => void) | null>(null); // the loaded view, waiting for a composition to end
  const grabFocus = useRef(true); // the view takes the focus from here, never from where the person went meanwhile

  useEffect(() => {
    if (Pane || error) return;
    let gone = false;
    const timer = setTimeout(() => setSlow(true), SLOW_MS);
    load().then(
      (P) => {
        const show = () => {
          if (gone) return;
          if (composing.current) {
            swap.current = show;
            return;
          }
          grabFocus.current = document.activeElement === box.current;
          // At once, effects included: no key falls between this box and xterm.
          flushSync(() => setPane(() => P));
        };
        show();
      },
      (err) => {
        if (gone) return;
        // Retry starts clean: what was typed is not on screen to check.
        typed.clear();
        composing.current = false;
        setError(errorText(err));
      },
    );
    return () => {
      gone = true;
      swap.current = null;
      clearTimeout(timer);
    };
  }, [Pane, error]);

  // Closed before its view mounted: what the view does on closing is done here.
  // A shell reopened in a server's folder ends with its tab.
  const drawn = useRef(false);
  drawn.current = Pane !== null;
  useEffect(
    () => () => {
      if (drawn.current) return;
      if (remoteId && root) void Terminals.Close(remoteId).catch(() => {});
      if (tabId) take(tabId);
    },
    [remoteId, root, tabId],
  );

  useLayoutEffect(() => {
    if (active && !error) box.current?.focus();
  }, [active, error]);

  if (Pane) return <Pane {...props} typed={typed} grabFocus={grabFocus.current} />;
  if (error)
    return (
      <div className="flex size-full items-center justify-center gap-2 bg-[#0a0a0a] p-6 text-sm text-muted-fg">
        <span role="alert" className="select-text">
          {t("shell.terminal.load_failed", { error })}
        </span>
        <button type="button" onClick={() => setError("")} className="shrink-0 underline hover:text-fg">
          {t("common.retry")}
        </button>
      </div>
    );
  const takeText = (el: HTMLTextAreaElement) => {
    typed.text(el.value);
    el.value = "";
  };
  const composed = (el: HTMLTextAreaElement) => {
    composing.current = false;
    takeText(el);
    if (swap.current) setTimeout(swap.current, COMPOSED_MS);
  };
  return (
    <div aria-busy className="relative size-full bg-[#0a0a0a] py-1 pl-2">
      {slow && <span className="text-xs text-muted-fg">{t("common.loading")}</span>}
      <textarea
        ref={box}
        aria-label={t("common.loading")}
        autoCapitalize="off"
        autoCorrect="off"
        spellCheck={false}
        className="absolute inset-0 size-full resize-none bg-transparent text-transparent caret-transparent outline-none"
        onKeyDown={(e) => {
          if (e.nativeEvent.isComposing) return;
          const data = keyData(e.nativeEvent);
          if (data === null) return;
          e.preventDefault();
          e.stopPropagation(); // as xterm does: not a shortcut of the window's too
          typed.key(data);
        }}
        onCompositionStart={() => (composing.current = true)}
        onInput={(e) => !(e.nativeEvent as InputEvent).isComposing && takeText(e.currentTarget)}
        onCompositionEnd={(e) => composed(e.currentTarget)}
        // One whose end is never told must not hold the view back.
        onBlur={(e) => composing.current && composed(e.currentTarget)}
      />
    </div>
  );
}
