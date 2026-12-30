import { useCallback, useEffect, useRef, useState } from "react";
import { Git } from "../bindings/github.com/Guria-Studio/orch/desktop";
import { codedText } from "./coded";
import { codedToast, type ToastInput } from "./toasts";
import { GIT_CHANGED_EVENT, GIT_STATUS_EVENT, gitErrorText, tidyStatus, type ScmStatus } from "./scm";
import { remoteGuard, type Guard, type ServersState } from "./servers";

const POLL_MS = 15_000;

export type Refusal = Extract<Guard, { ok: false }>;

// FR-33 / D23: what Source Control shows for a root. The last status stays on
// screen while its server is offline, marked offline; a local root is never
// marked.
export type StatusView = { status: ScmStatus | null; offline: Refusal | null };

export function statusView(root: string, last: ScmStatus | null, servers: ServersState): StatusView {
  return { status: last, offline: gitRefusal(root, servers) };
}

// An action that reaches the root (stage, commit, discard, a status read):
// null when it may go ahead, else the refusal. Nothing is queued.
export function gitRefusal(root: string, servers: ServersState): Refusal | null {
  const g = remoteGuard("git", root, servers);
  return g.ok ? null : g;
}

// The same for quick open and search over a scope.
export function scopeRefusal(action: "quickOpen" | "search", root: string, servers: ServersState): Refusal | null {
  const g = remoteGuard(action, root, servers);
  return g.ok ? null : g;
}

// The sentence for a refusal, in the language of the page.
export const refusalText = (r: Refusal): string => codedText(r.code, r.params, "");
// The same refusal as a toast: what an action that was stopped says.
export const refusalToast = (r: Refusal): ToastInput => codedToast("warning", r.code, r.params, "");

const NO_SERVERS: ServersState = { servers: [] };

// The folder's git status, read when the window gets focus, after any change
// the app makes (GIT_CHANGED_EVENT) and, only while `active` (the panel is
// open) and the window visible, every 15 s: edits made outside the window (an
// agent, an editor) show up without a tight loop. The Go side shares answers
// asked within 300 ms of each other.
export function useGitStatus(root: string, active: boolean, servers: ServersState = NO_SERVERS) {
  const [status, setStatus] = useState<ScmStatus | null>(null);
  // Read at call time: an offline server is not asked, so its last status stays.
  const serversRef = useRef(servers);
  serversRef.current = servers;
  const view = statusView(root, status, servers);
  const reachable = view.offline === null;
  const [error, setError] = useState("");
  const seq = useRef(0);

  const refresh = useCallback(async () => {
    if (!root || gitRefusal(root, serversRef.current)) return;
    const n = ++seq.current;
    try {
      const s = await Git.Status(root);
      if (n === seq.current) {
        const next = tidyStatus(s);
        setStatus(next);
        setError("");
        window.dispatchEvent(new CustomEvent(GIT_STATUS_EVENT, { detail: { root, status: next } }));
      }
    } catch (err) {
      if (n === seq.current) setError(gitErrorText(err));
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

  // The server coming back is a reason to read again.
  useEffect(() => {
    if (reachable) void refresh();
  }, [reachable, refresh]);

  useEffect(() => {
    if (!active) return;
    void refresh();
    const t = setInterval(() => document.visibilityState === "visible" && void refresh(), POLL_MS);
    return () => clearInterval(t);
  }, [active, refresh]);

  return { status, error, refresh, offline: view.offline };
}
