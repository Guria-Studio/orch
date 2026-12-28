// For the screens that read once and hear of no change made elsewhere (the
// CLI, another window, a terminal): read again when the window is back. A
// screen shown again mounts, so it reads anyway.
import { useEffect, useRef, useState } from "react";

export const RETURN_GAP_MS = 5_000;

/**
 * Calls read when the window comes back to the front, at most every gapMs
 * counted from the mount (the screen's own first read). A window that comes
 * back fires both focus and visibilitychange.
 */
export function useOnReturn(read: () => void, gapMs = RETURN_GAP_MS) {
  const latest = useRef(read);
  latest.current = read;
  useEffect(() => {
    let last = Date.now();
    const wake = () => {
      if (document.visibilityState === "hidden" || Date.now() - last < gapMs) return;
      last = Date.now();
      latest.current();
    };
    window.addEventListener("focus", wake);
    document.addEventListener("visibilitychange", wake);
    return () => {
      window.removeEventListener("focus", wake);
      document.removeEventListener("visibilitychange", wake);
    };
  }, [gapMs]);
}

/**
 * Keeps an old answer from covering a newer one: ask() before each read, and
 * call what it returns when the answer is in: false means drop it. A question
 * that fails takes nothing from the older ones. supersede() drops every answer
 * still on its way, after an action that changed what they would say.
 */
export function useLatest() {
  const [latest] = useState(() => {
    let asked = 0;
    let taken = 0;
    return {
      ask() {
        const n = ++asked;
        return () => (n > taken ? ((taken = n), true) : false);
      },
      supersede() {
        taken = asked;
      },
    };
  });
  return latest;
}
