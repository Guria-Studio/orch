import { useCallback, useEffect, useRef, useState } from "react";
import { Git } from "../bindings/github.com/Guria-Studio/orch/desktop";
import { GIT_CHANGED_EVENT, tidyStatus, type ScmStatus } from "./scm";

const POLL_MS = 15_000;

// The folder's git status, read when the window gets focus, after any change
// the app makes (GIT_CHANGED_EVENT) and, only while `active` (the panel is
// open) and the window visible, every 15 s: edits made outside the window (an
// agent, an editor) show up without a tight loop. The Go side shares answers
// asked within 300 ms of each other.
export function useGitStatus(root: string, active: boolean) {
  const [status, setStatus] = useState<ScmStatus | null>(null);
  const [error, setError] = useState("");
  const seq = useRef(0);

  const refresh = useCallback(async () => {
    if (!root) return;
    const n = ++seq.current;
    try {
      const s = await Git.Status(root);
      if (n === seq.current) {
        setStatus(tidyStatus(s));
        setError("");
      }
    } catch (err) {
      if (n === seq.current) setError(String((err as Error)?.message ?? err));
    }
  }, [root]);

  useEffect(() => {
    setStatus(null);
    setError("");
    void refresh();
  }, [root, refresh]);

  useEffect(() => {
    const on = () => void refresh();
    window.addEventListener("focus", on);
    window.addEventListener(GIT_CHANGED_EVENT, on);
    return () => {
      window.removeEventListener("focus", on);
      window.removeEventListener(GIT_CHANGED_EVENT, on);
    };
  }, [refresh]);

  useEffect(() => {
    if (!active) return;
    void refresh();
    const t = setInterval(() => document.visibilityState === "visible" && void refresh(), POLL_MS);
    return () => clearInterval(t);
  }, [active, refresh]);

  return { status, error, refresh };
}
